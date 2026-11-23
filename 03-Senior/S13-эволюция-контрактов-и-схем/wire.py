"""Сохранённое бинарное событие читают две независимо скомпилированные схемы."""

import argparse
from pathlib import Path
import sys
import tempfile
from grpc_tools import protoc
from google.protobuf import descriptor_pb2, descriptor_pool, message_factory
from kafka import KafkaConsumer, KafkaProducer, TopicPartition

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(next(HERE.parent.glob("S07-*"))))
from recover import broker_for


def message(version, work):
    schema = HERE / "контракты"
    out = work / (version + ".pb")
    if protoc.main(
        [
            "protoc",
            "-I" + str(schema),
            "--descriptor_set_out=" + str(out),
            str(schema / (version + ".proto")),
        ]
    ):
        raise ValueError("ошибка компиляции схемы")
    definitions = descriptor_pb2.FileDescriptorSet.FromString(out.read_bytes())
    pool = descriptor_pool.DescriptorPool()
    for file in definitions.file:
        pool.Add(file)
    return message_factory.GetMessageClass(pool.FindMessageTypeByName("history.Price"))


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    args = cli.parse_args()
    with tempfile.TemporaryDirectory() as temp, broker_for(args.project) as (broker, topic):
        old, new = (message(v, Path(temp)) for v in ["v1", "v2"])
        producer = KafkaProducer(bootstrap_servers=broker, acks="all")
        try:
            for event in [
                old(minor=12500, legacy_label="legacy"),
                new(minor=12500, currency="RUB"),
            ]:
                producer.send(topic, key=b"A", value=event.SerializeToString()).get(timeout=15)
        finally:
            producer.close()
        client = KafkaConsumer(
            bootstrap_servers=broker, group_id=topic + ".history", enable_auto_commit=False
        )
        try:
            partition = TopicPartition(topic, 0)
            client.assign([partition])
            client.seek_to_beginning(partition)
            for offset in range(2):
                result = client.poll(timeout_ms=15000, max_records=1)
                record = result[partition][0]
                if record.offset != offset:
                    raise ValueError("unexpected position")
                v1, v2 = old.FromString(record.value), new.FromString(record.value)
                currency = v2.currency or ("RUB" if args.project == "shop" else "unknown_currency")
                print("offset", offset, "v1", v1.minor, v1.legacy_label, "v2", v2.minor, currency)
                assert v1.minor == v2.minor == 12500
                assert v2.currency == ("" if offset == 0 else "RUB")
                assert v1.legacy_label == ("legacy" if offset == 0 else "")
        finally:
            client.close(autocommit=False)


if __name__ == "__main__":
    main()

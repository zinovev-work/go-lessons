package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	price "example.com/prices/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type catalog struct {
	price.UnimplementedPricesServer
	delay   time.Duration
	amounts map[string]int64
}

func (c *catalog) GetPrices(ctx context.Context, in *price.PricesRequest) (*price.PricesReply, error) {
	if len(in.Sku) == 0 {
		return nil, status.Error(codes.InvalidArgument, "нужен хотя бы один код")
	}
	timer := time.NewTimer(c.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	out := new(price.PricesReply)
	for _, sku := range in.Sku {
		amount, ok := c.amounts[sku]
		out.Prices = append(out.Prices, &price.Price{Sku: sku, AmountKopecks: amount, Found: ok})
	}
	return out, nil
}

func run() error {
	listen := flag.Bool("serve", false, "запустить сервер")
	addr := flag.String("addr", "127.0.0.1:50051", "адрес gRPC")
	delay := flag.Duration("delay", 0, "задержка источника")
	budget := flag.Duration("timeout", time.Second, "бюджет клиента")
	flag.Parse()
	if *listen {
		l, err := net.Listen("tcp", *addr)
		if err != nil {
			return err
		}
		server := grpc.NewServer()
		price.RegisterPricesServer(server, &catalog{delay: *delay, amounts: map[string]int64{"A": 199, "ZERO": 0}})
		return server.Serve(l)
	}
	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), *budget)
	defer cancel()
	reply, err := price.NewPricesClient(conn).GetPrices(ctx, &price.PricesRequest{Sku: flag.Args()})
	if err != nil {
		return err
	}
	for _, p := range reply.Prices {
		fmt.Println(p.Sku, p.AmountKopecks, p.Found)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

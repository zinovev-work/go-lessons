FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends poppler-utils tesseract-ocr tesseract-ocr-eng python3-reportlab python3-pil \
    && rm -rf /var/lib/apt/lists/*
COPY make-docs.py /make-docs.py
ENTRYPOINT ["python3", "/make-docs.py"]

package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func main() {
	role := os.Getenv("ROLE")
	exporter, err := otlptracehttp.New(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", role))),
	)
	tracer := provider.Tracer("marketplace")
	if os.Getenv("TRANSPORT") == "grpc" {
		log.Fatal(serveRPC(role, tracer))
	}
	propagator := propagation.TraceContext{}
	client := &http.Client{Timeout: 2 * time.Second}
	http.HandleFunc("GET /price", func(w http.ResponseWriter, r *http.Request) {
		parent := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(parent, role+".price", trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		log.Printf("service=%s trace_id=%s", role, span.SpanContext().TraceID())
		if role == "price" {
			time.Sleep(150 * time.Millisecond)
			fmt.Fprintln(w, 125)
			return
		}
		ctx, outgoing := tracer.Start(ctx, "call price", trace.WithSpanKind(trace.SpanKindClient))
		defer outgoing.End()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://price:8080/price", nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		propagator.Inject(ctx, propagation.HeaderCarrier(req.Header))
		resp, err := client.Do(req)
		if err != nil {
			http.Error(w, "источник цен недоступен", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		if _, err := io.Copy(w, resp.Body); err != nil {
			log.Print(err)
		}
	})
	log.Fatal(http.ListenAndServe(":8080", nil))
}

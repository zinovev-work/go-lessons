package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	price "example.com/marketplace/tracing/gen"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

var outcomes = promauto.NewCounterVec(prometheus.CounterOpts{Name: "http_requests_total", Help: "Ответы витрины по исходу."}, []string{"route", "outcome"})
var latency = promauto.NewHistogramVec(prometheus.HistogramOpts{Name: "http_request_duration_seconds", Help: "Время ответа витрины.", Buckets: []float64{.05, .1, .15, .2, .3, .5, 1, 2}}, []string{"route"})

type source struct {
	price.UnimplementedPricesServer
	tracer trace.Tracer
}

func (s *source) GetPrices(ctx context.Context, in *price.PricesRequest) (*price.PricesReply, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	carrier := propagation.MapCarrier{}
	for _, key := range (propagation.TraceContext{}).Fields() {
		if values := md.Get(key); len(values) > 0 {
			carrier.Set(key, values[0])
		}
	}
	ctx, span := s.tracer.Start(propagation.TraceContext{}.Extract(ctx, carrier), "Prices.GetPrices", trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()
	log.Printf("service=price trace_id=%s", span.SpanContext().TraceID())
	delay := 150 * time.Millisecond
	if raw := os.Getenv("PRICE_DELAY"); raw != "" {
		var err error
		delay, err = time.ParseDuration(raw)
		if err != nil {
			return nil, status.Error(codes.Internal, "настройка задержки")
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	result := new(price.PricesReply)
	for _, sku := range in.Sku {
		p := &price.Price{Sku: sku}
		if sku == "A" {
			p.Found = true
			p.AmountKopecks = 199
		}
		result.Prices = append(result.Prices, p)
	}
	return result, nil
}

func serveRPC(role string, tracer trace.Tracer) error {
	if role == "price" {
		l, err := net.Listen("tcp", ":50051")
		if err != nil {
			return err
		}
		server := grpc.NewServer()
		price.RegisterPricesServer(server, &source{tracer: tracer})
		return server.Serve(l)
	}
	conn, err := grpc.NewClient("price:50051", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	client := price.NewPricesClient(conn)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("GET /price", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() { latency.WithLabelValues("/price").Observe(time.Since(start).Seconds()) }()
		parent := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(parent, "shop.price", trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		log.Printf("service=shop trace_id=%s", span.SpanContext().TraceID())
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ctx, call := tracer.Start(ctx, "call price", trace.WithSpanKind(trace.SpanKindClient))
		carrier := propagation.MapCarrier{}
		if os.Getenv("PROPAGATE") != "off" {
			propagation.TraceContext{}.Inject(ctx, carrier)
		}
		ctx = metadata.NewOutgoingContext(ctx, metadata.New(map[string]string(carrier)))
		result, err := client.GetPrices(ctx, &price.PricesRequest{Sku: []string{"A"}})
		call.End()
		if err != nil || len(result.GetPrices()) != 1 || !result.Prices[0].Found {
			outcomes.WithLabelValues("/price", "error").Inc()
			http.Error(w, "цена недоступна", http.StatusBadGateway)
			return
		}
		outcomes.WithLabelValues("/price", "ok").Inc()
		fmt.Fprintln(w, result.Prices[0].AmountKopecks)
	})
	return http.ListenAndServe(":8080", mux)
}

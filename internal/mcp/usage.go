package mcp

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/kostyay/ecom/provider"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type toolUsage struct {
	local  *slog.Logger
	remote otellog.Logger
	tracer trace.Tracer
}

func startUsage(ctx context.Context, local *slog.Logger) (toolUsage, func(context.Context) error, error) {
	usage := toolUsage{local: local}
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return usage, func(context.Context) error { return nil }, nil
	}

	logs, err := otlploghttp.New(ctx)
	if err != nil {
		return usage, nil, err
	}
	traces, err := otlptracehttp.New(ctx)
	if err != nil {
		return usage, nil, errors.Join(err, logs.Shutdown(ctx))
	}
	identity := resource.NewSchemaless(attribute.String("service.name", "commerce-mcp"))
	logProvider := log.NewLoggerProvider(log.WithResource(identity), log.WithProcessor(log.NewBatchProcessor(logs)))
	traceProvider := sdktrace.NewTracerProvider(sdktrace.WithResource(identity), sdktrace.WithBatcher(traces))
	usage.remote = logProvider.Logger("ecom/mcp")
	usage.tracer = traceProvider.Tracer("ecom/mcp")
	return usage, func(ctx context.Context) error {
		return errors.Join(logProvider.Shutdown(ctx), traceProvider.Shutdown(ctx))
	}, nil
}

func (usage toolUsage) record(ctx context.Context, tool, providerName string, started time.Time, err error) {
	outcome := "ok"
	if code, ok := provider.ErrorCodeOf(err); ok {
		outcome = string(code)
	} else if err != nil {
		outcome = "error"
	}
	finished := time.Now()
	duration := float64(finished.Sub(started)) / float64(time.Millisecond)
	usage.local.InfoContext(ctx, "mcp.tool", "tool", tool, "provider", providerName, "outcome", outcome, "duration_ms", duration)

	if usage.tracer != nil {
		ctx, span := usage.tracer.Start(context.WithoutCancel(ctx), "mcp.tool "+tool, trace.WithTimestamp(started),
			trace.WithAttributes(attribute.String("tool", tool), attribute.String("provider", providerName),
				attribute.String("outcome", outcome)))
		if err != nil {
			span.SetStatus(codes.Error, outcome)
		}
		defer span.End(trace.WithTimestamp(finished))

		var record otellog.Record
		record.SetTimestamp(finished)
		record.SetBody(attribute.StringValue("mcp.tool"))
		record.SetSeverity(otellog.SeverityInfo)
		record.AddAttributes(attribute.String("tool", tool), attribute.String("provider", providerName),
			attribute.String("outcome", outcome), attribute.Float64("duration_ms", duration))
		usage.remote.Emit(ctx, record)
	}
}

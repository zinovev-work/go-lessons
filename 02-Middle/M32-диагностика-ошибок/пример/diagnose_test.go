package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
)

type FieldError struct{ Row int }

func (e *FieldError) Error() string {
	return fmt.Sprintf("запись %d: неверная цена", e.Row)
}

func outcome(err error) (int, string) {
	var field *FieldError
	switch {
	case errors.As(err, &field):
		return 422, "invalid_file"
	case errors.Is(err, context.DeadlineExceeded):
		return 504, "source_timeout"
	default:
		return 500, "internal"
	}
}

func report(logger *slog.Logger, job int, stage string, attempt int, err error) (int, string) {
	status, code := outcome(err)
	logger.Warn("импорт остановлен", "job_id", job, "stage", stage, "attempt", attempt, "code", code)
	return status, code
}

func TestReport(t *testing.T) {
	for _, tc := range []struct {
		stage           string
		cause           error
		attempt, status int
		code            string
	}{
		{"parse", &FieldError{Row: 3}, 1, 422, "invalid_file"},
		{"fetch", context.DeadlineExceeded, 2, 504, "source_timeout"},
	} {
		var journal bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&journal, nil))
		err := fmt.Errorf("импорт: %w", fmt.Errorf("%s: %w", tc.stage, tc.cause))
		status, code := report(logger, 17, tc.stage, tc.attempt, err)
		if status != tc.status || code != tc.code {
			t.Fatal(status, code)
		}
		var line struct {
			Job     int `json:"job_id"`
			Stage   string
			Attempt int
			Code    string
		}
		if err := json.Unmarshal(journal.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		if line.Job != 17 || line.Stage != tc.stage || line.Attempt != tc.attempt || line.Code != code {
			t.Fatal(line)
		}
		t.Log(line.Job, line.Stage, line.Attempt, status, code)
	}
}

package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type Input struct {
	Instruction string
	History     []Turn
	Text        string
	Format      json.RawMessage
}

// Turn is a completed user request and assistant reply from application storage.
type Turn struct {
	User      string `json:"user"`
	Assistant string `json:"assistant"`
}

type Usage struct {
	InputTokens  int `json:"prompt_tokens"`
	OutputTokens int `json:"completion_tokens"`
}

type Reply struct {
	Text   string
	Model  string
	Finish string
	Usage  Usage
}

type Generator interface {
	Generate(context.Context, Input) (Reply, error)
}

type HTTPError struct {
	Status     int
	RetryAfter string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("model returned http %d", e.Status)
}

type Client struct {
	HTTP     *http.Client
	Endpoint string
	Key      string
	Model    string
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type request struct {
	Model    string          `json:"model"`
	Messages []message       `json:"messages"`
	Format   json.RawMessage `json:"response_format,omitempty"`
}

type response struct {
	Model   string `json:"model"`
	Usage   *Usage `json:"usage"`
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
		} `json:"message"`
		Finish string `json:"finish_reason"`
	} `json:"choices"`
}

func (c Client) Generate(ctx context.Context, input Input) (Reply, error) {
	messages := make([]message, 0, 2*len(input.History)+2)
	if input.Instruction != "" {
		messages = append(messages, message{Role: "system", Content: input.Instruction})
	}
	for _, turn := range input.History {
		messages = append(messages,
			message{Role: "user", Content: turn.User},
			message{Role: "assistant", Content: turn.Assistant},
		)
	}
	messages = append(messages, message{Role: "user", Content: input.Text})
	data, err := json.Marshal(request{Model: c.Model, Messages: messages, Format: input.Format})
	if err != nil {
		return Reply{}, fmt.Errorf("encode model request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(data))
	if err != nil {
		return Reply{}, fmt.Errorf("prepare model request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Reply{}, fmt.Errorf("send model request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Reply{}, &HTTPError{Status: resp.StatusCode, RetryAfter: resp.Header.Get("Retry-After")}
	}

	const maxBodyBytes = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return Reply{}, fmt.Errorf("read model reply: %w", err)
	}
	if len(body) > maxBodyBytes {
		return Reply{}, fmt.Errorf("model reply exceeds %d bytes", maxBodyBytes)
	}
	var out response
	if err := json.Unmarshal(body, &out); err != nil {
		return Reply{}, fmt.Errorf("decode model reply: %w", err)
	}
	if out.Usage == nil || len(out.Choices) != 1 || out.Model == "" {
		return Reply{}, fmt.Errorf("model reply has incomplete metadata")
	}
	if out.Usage.InputTokens < 0 || out.Usage.OutputTokens < 0 {
		return Reply{}, fmt.Errorf("model reply has negative token counts")
	}
	choice := out.Choices[0]
	if choice.Message.Refusal != nil {
		return Reply{Model: out.Model, Finish: "refusal", Usage: *out.Usage}, nil
	}
	if choice.Message.Content == nil || choice.Finish == "" {
		return Reply{}, fmt.Errorf("model reply has no text or finish reason")
	}
	return Reply{
		Text:   *choice.Message.Content,
		Model:  out.Model,
		Finish: choice.Finish,
		Usage:  *out.Usage,
	}, nil
}

func CostUSD(u Usage, inputPerMillion, outputPerMillion float64) float64 {
	return (float64(u.InputTokens)*inputPerMillion + float64(u.OutputTokens)*outputPerMillion) / 1_000_000
}

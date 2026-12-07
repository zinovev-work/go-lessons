package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

type page struct {
	Items  []string `json:"items"`
	Cursor *string  `json:"cursor"`
}
type state struct {
	IDs    []string
	Cursor string
	Done   bool
}
type source struct {
	url    string
	client *http.Client
	pause  func(context.Context, time.Duration) error
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s source) fetch(ctx context.Context, cursor string) (page, time.Duration, error) {
	u, err := url.Parse(s.url)
	if err != nil {
		return page{}, 0, err
	}
	q := u.Query()
	q.Set("cursor", cursor)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return page{}, 0, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return page{}, 0, err
	}
	defer res.Body.Close()
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		return page{}, 0, errors.New("ожидался application/json")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil {
		return page{}, 0, err
	}
	if len(body) > 65536 {
		return page{}, 0, errors.New("слишком большая страница")
	}
	if res.StatusCode != 200 {
		var problem struct{ Code string }
		if err := json.Unmarshal(body, &problem); err != nil || problem.Code == "" {
			return page{}, 0, errors.New("нет кода ошибки")
		}
		delay := time.Duration(0)
		switch res.StatusCode {
		case 503:
			delay = 20 * time.Millisecond
		case 429:
			sec, err := strconv.ParseInt(res.Header.Get("Retry-After"), 10, 32)
			if err == nil && sec > 0 {
				delay = time.Duration(sec) * time.Second
			}
		}
		return page{}, delay, fmt.Errorf("HTTP %d: %s", res.StatusCode, problem.Code)
	}
	var p page
	if err := json.Unmarshal(body, &p); err != nil {
		return page{}, 0, err
	}
	if p.Items == nil || p.Cursor == nil {
		return page{}, 0, errors.New("нет items или cursor")
	}
	return p, 0, nil
}

func (s source) read(ctx context.Context, cursor string) (page, error) {
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return page{}, err
		}
		p, delay, err := s.fetch(ctx, cursor)
		if err == nil {
			return p, nil
		}
		if delay == 0 || attempt == 3 {
			return page{}, err
		}
		if err := s.pause(ctx, delay); err != nil {
			return page{}, err
		}
	}
}

func (s source) scan(ctx context.Context, current state, save func(state) error) error {
	seen := map[string]bool{}
	for _, id := range current.IDs {
		seen[id] = true
	}
	visited := map[string]bool{}
	for !current.Done {
		visited[current.Cursor] = true
		p, err := s.read(ctx, current.Cursor)
		if err != nil {
			return err
		}
		next := *p.Cursor
		if next != "" && visited[next] {
			return errors.New("курсор повторился")
		}
		ids := slices.Clone(current.IDs)
		for _, id := range p.Items {
			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
		current = state{IDs: ids, Cursor: next, Done: next == ""}
		if err := save(current); err != nil {
			return err
		}
	}
	return nil
}

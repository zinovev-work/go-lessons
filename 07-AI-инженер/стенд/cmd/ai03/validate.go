package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var errJSON = errors.New("invalid json")

type price struct {
	SKU      string `json:"sku"`
	Amount   int64  `json:"price_kopecks"`
	Currency string `json:"currency"`
	Date     string `json:"date"`
}

type operation struct {
	Code     string `json:"code"`
	Amount   int64  `json:"amount_kopecks"`
	Currency string `json:"currency"`
	Date     string `json:"date"`
}

func exactObject(raw string, dst any, required ...string) error {
	if !json.Valid([]byte(raw)) {
		return errJSON
	}
	d := json.NewDecoder(strings.NewReader(raw))
	open, err := d.Token()
	if err != nil || open != json.Delim('{') {
		return errors.New("expected object")
	}
	fields := make(map[string]bool, len(required))
	for _, name := range required {
		fields[name] = false
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return errJSON
		}
		name, ok := key.(string)
		if !ok {
			return errJSON
		}
		seen, known := fields[name]
		if !known {
			return errors.New("unknown field")
		}
		if seen {
			return errors.New("duplicate field")
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return errJSON
		}
		if string(value) == "null" {
			return errors.New("null field")
		}
		fields[name] = true
	}
	for _, seen := range fields {
		if !seen {
			return errors.New("missing field")
		}
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return errors.New("invalid field type")
	}
	return nil
}

func validatePrice(raw, sku string, cutoff time.Time) error {
	var p price
	if err := exactObject(raw, &p, "sku", "price_kopecks", "currency", "date"); err != nil {
		return err
	}
	if p.SKU != sku {
		return errors.New("unexpected sku")
	}
	return validateFields(p.Amount, p.Currency, p.Date, cutoff)
}

func validateOperation(raw, code string, cutoff time.Time) error {
	var op operation
	if err := exactObject(raw, &op, "code", "amount_kopecks", "currency", "date"); err != nil {
		return err
	}
	if op.Code != code {
		return errors.New("unexpected instrument code")
	}
	return validateFields(op.Amount, op.Currency, op.Date, cutoff)
}

func validateFields(amount int64, currency, date string, cutoff time.Time) error {
	if amount <= 0 {
		return errors.New("expected positive minor-unit amount")
	}
	if currency != "RUB" && currency != "USD" {
		return errors.New("unsupported currency")
	}
	when, err := time.Parse(time.DateOnly, date)
	if err != nil || when.After(cutoff) {
		return errors.New("invalid date")
	}
	return nil
}

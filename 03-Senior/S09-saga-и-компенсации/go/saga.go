package sagacheck

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInsufficientQuota = errors.New("недостаточно свободной квоты")
	ErrAlreadyPaid       = errors.New("оплата уже подтверждена, освобождение запрещено")
	ErrInvalidTransition = errors.New("недопустимый переход состояния саги")
)

type Hold struct {
	OrderID string
	Size    int
	State   string // "reserved", "released", "denied"
}

type SagaSystem struct {
	mu      sync.Mutex
	free    int
	holds   map[string]Hold
	paid    map[string]bool
	declined map[string]bool
	history map[string][]string
}

func NewSagaSystem(initialFree int) *SagaSystem {
	return &SagaSystem{
		free:     initialFree,
		holds:    make(map[string]Hold),
		paid:     make(map[string]bool),
		declined: make(map[string]bool),
		history:  make(map[string][]string),
	}
}

func (s *SagaSystem) record(orderID, state string) {
	s.history[orderID] = append(s.history[orderID], state)
}

// Reserve attempts to reserve size units atomically; idempotent on repeated Reserve for the same order.
func (s *SagaSystem) Reserve(orderID string, size int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.holds[orderID]; !exists {
		s.record(orderID, "reserve_requested")
	} else {
		// Idempotent replay after lost Reserve reply.
		return nil
	}
	if s.free < size {
		s.holds[orderID] = Hold{OrderID: orderID, Size: size, State: "denied"}
		s.record(orderID, "denied")
		return fmt.Errorf("%s: %w", orderID, ErrInsufficientQuota)
	}
	s.free -= size
	s.holds[orderID] = Hold{OrderID: orderID, Size: size, State: "reserved"}
	s.record(orderID, "reserved")
	return nil
}

// Pay records authoritative payment outcome (simulating lost reply via returnLostReply).
func (s *SagaSystem) Pay(orderID string, approve bool, returnLostReply bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.paid[orderID] {
		return nil
	}
	if s.declined[orderID] {
		return errors.New("заказ уже отклонён платежом")
	}
	if approve {
		s.paid[orderID] = true
		if returnLostReply {
			return errors.New("payment committed, reply lost")
		}
		s.record(orderID, "paid")
		return nil
	}
	s.declined[orderID] = true
	return errors.New("оплата отклонена шлюзом")
}

// ResolvePayment checks authoritative payment status after a lost reply and completes coordinator history.
func (s *SagaSystem) ResolvePayment(orderID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.paid[orderID] {
		return errors.New("оплата не подтверждена")
	}
	hist := s.history[orderID]
	if len(hist) == 0 || hist[len(hist)-1] != "paid" {
		s.record(orderID, "paid")
	}
	return nil
}

// CompensateRelease frees a previously reserved hold idempotently ONLY if payment was declined/unpaid.
func (s *SagaSystem) CompensateRelease(orderID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.paid[orderID] {
		return ErrAlreadyPaid
	}
	h, ok := s.holds[orderID]
	if !ok || h.State == "denied" {
		return ErrInvalidTransition
	}
	if h.State == "released" {
		// Idempotent replay of compensation command: never add size back to free twice!
		return nil
	}
	s.record(orderID, "release_requested")
	s.free += h.Size
	h.State = "released"
	s.holds[orderID] = h
	s.record(orderID, "cancelled")
	return nil
}

func (s *SagaSystem) State(orderID string) (free int, hold Hold, hist []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]string, len(s.history[orderID]))
	copy(cp, s.history[orderID])
	return s.free, s.holds[orderID], cp
}

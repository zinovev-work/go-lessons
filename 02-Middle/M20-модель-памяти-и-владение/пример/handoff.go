package ownership

import "context"

// process возвращается после последнего чтения строки. Переданный срез остаётся у работника до возврата.
func Run(ctx context.Context, rows []string, capacity int, clone bool, process func(context.Context, []byte)) {
	input := make(chan []byte, capacity)
	ack := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case row, ok := <-input:
				if !ok {
					return
				}
				process(ctx, row)
				if !clone {
					select {
					case ack <- struct{}{}:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
	defer func() { close(input); <-done }()
	var buffer []byte
	for _, line := range rows {
		buffer = append(buffer[:0], line...)
		row := buffer
		if clone {
			row = append([]byte(nil), buffer...)
		}
		select {
		case input <- row:
		case <-ctx.Done():
			return
		}
		if !clone {
			select {
			case <-ack:
			case <-ctx.Done():
				return
			}
		}
	}
}

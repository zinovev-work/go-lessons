package rates

import (
	"fmt"
	"io"
	"time"
)

// Observation задаёт календарный день и стоимость. Nil обозначает отсутствие оценки.
type Observation struct {
	Day    string
	Amount *int64
}

// Chart рисует ставку ступенями. Стоимости в копейках показаны отдельными точками.
// Дни уникальны и идут по возрастанию; ставки отсортированы функцией Parse.
func Chart(w io.Writer, rates []Rate, observations []Observation) error {
	if len(observations) < 2 {
		return fmt.Errorf("нужны хотя бы два дня")
	}
	var dates []time.Time
	var peak int64 = 1
	for _, o := range observations {
		day, err := time.Parse(time.DateOnly, o.Day)
		if err != nil {
			return err
		}
		if len(dates) > 0 && !day.After(dates[len(dates)-1]) {
			return fmt.Errorf("дни не возрастают")
		}
		dates = append(dates, day)
		if o.Amount != nil {
			if *o.Amount < 0 {
				return fmt.Errorf("в этой диаграмме стоимость должна быть неотрицательной")
			}
			if *o.Amount > peak {
				peak = *o.Amount
			}
		}
	}
	// Для учёта всех скачков сохраняем точки смены даже между датами оценки.
	first, last := dates[0], dates[len(dates)-1]
	x := func(t time.Time) float64 { return 60 + 400*t.Sub(first).Hours()/last.Sub(first).Hours() }
	low, high := 0, 1
	for _, r := range rates {
		if r.Value < low {
			low = r.Value
		}
		if r.Value > high {
			high = r.Value
		}
	}
	y := func(value int) float64 { return 120 - 75*(float64(value)-float64(low))/(float64(high)-float64(low)) }
	var drawing string
	current, known := At(rates, observations[0].Day)
	if known {
		drawing = fmt.Sprintf("M %.1f %.1f", x(first), y(current.Value))
	}
	for _, r := range rates {
		day, err := time.Parse(time.DateOnly, r.Day)
		if err != nil {
			return err
		}
		if !day.After(first) || day.After(last) {
			continue
		}
		if drawing == "" {
			drawing = fmt.Sprintf("M %.1f %.1f", x(day), y(r.Value))
		} else {
			drawing += fmt.Sprintf(" H %.1f V %.1f", x(day), y(r.Value))
		}
	}
	if drawing != "" {
		drawing += fmt.Sprintf(" H %.1f", x(last))
	}
	_, err := fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 520 290">
<text x="12" y="24">Ставка, процентов годовых (%d…%d)</text>
<path d="%s" stroke="navy" fill="none"/>
<text x="12" y="159">Стоимость, копеек (0…%d)</text>
<text x="35" y="280">%s</text><text x="420" y="280">%s</text>
`, low, high, drawing, peak, observations[0].Day, observations[len(observations)-1].Day)
	if err != nil {
		return err
	}
	for i, o := range observations {
		if o.Amount == nil {
			continue
		}
		_, err = fmt.Fprintf(w, `<circle cx="%.1f" cy="%.1f" r="3"><title>%s: %d коп.</title></circle>`+"\n", x(dates[i]), 245-60*float64(*o.Amount)/float64(peak), o.Day, *o.Amount)
		if err != nil {
			return err
		}
	}
	_, err = io.WriteString(w, "</svg>\n")
	return err
}

package rates

import (
	"encoding/xml"
	"fmt"
	"sort"
	"time"
)

type Rate struct {
	Day   string `xml:"day,attr"`
	Value int    `xml:",chardata"`
}

func Parse(data []byte) ([]Rate, error) {
	var doc struct {
		XMLName xml.Name `xml:"rates"`
		Rows    []Rate   `xml:"rate"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	sort.Slice(doc.Rows, func(i, j int) bool { return doc.Rows[i].Day < doc.Rows[j].Day })
	for i, r := range doc.Rows {
		if _, err := time.Parse(time.DateOnly, r.Day); err != nil {
			return nil, err
		}
		if i > 0 && doc.Rows[i-1].Day == r.Day {
			return nil, fmt.Errorf("две ставки за %s", r.Day)
		}
	}
	return doc.Rows, nil
}

// At принимает день YYYY-MM-DD и отсортированный ряд из Parse.
func At(rows []Rate, day string) (Rate, bool) {
	i := sort.Search(len(rows), func(i int) bool { return rows[i].Day > day })
	if i == 0 {
		return Rate{}, false
	}
	return rows[i-1], true
}

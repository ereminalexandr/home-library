package platform

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// Date — дата без времени. В JSON выглядит как "2025-03-08", в базе — тип date.
type Date struct{ time.Time }

const dateLayout = "2006-01-02"

// Today — сегодняшняя дата в часовом поясе процесса (переменная TZ в манифесте).
func Today() Date {
	y, m, d := time.Now().Date()
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

func ParseDate(s string) (Date, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return Date{}, NewError(400, "bad_date", fmt.Sprintf("дата %q должна быть в формате ГГГГ-ММ-ДД", s))
	}
	return Date{t}, nil
}

func (d Date) String() string { return d.Format(dateLayout) }

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	p, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = p
	return nil
}

func (d Date) Value() (driver.Value, error) { return d.String(), nil }

func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		d.Time = v
		return nil
	case string:
		p, err := ParseDate(v)
		*d = p
		return err
	case []byte:
		p, err := ParseDate(string(v))
		*d = p
		return err
	}
	return fmt.Errorf("Date: неподдерживаемый тип %T", src)
}

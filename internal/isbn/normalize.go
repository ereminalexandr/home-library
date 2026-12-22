// Package isbn — проверка ISBN и поиск сведений о книге в открытых источниках.
package isbn

import (
	"errors"
	"strings"
)

var ErrInvalid = errors.New("неверный ISBN")

// Normalize принимает ISBN-10 или ISBN-13 в любом виде ("5-17-012345-X",
// "978 5 17 012345 6") и возвращает ISBN-13 из одних цифр.
// Контрольная цифра проверяется — это ловит опечатки и ошибки сканера.
func Normalize(raw string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(raw) {
		switch {
		case r >= '0' && r <= '9', r == 'X':
			b.WriteRune(r)
		case r == '-' || r == ' ' || r == '\u00a0' || r == '\t':
			// разделители игнорируем
		default:
			return "", ErrInvalid
		}
	}
	s := b.String()
	switch len(s) {
	case 10:
		if !valid10(s) {
			return "", ErrInvalid
		}
		return to13(s), nil
	case 13:
		if strings.ContainsRune(s, 'X') || !valid13(s) {
			return "", ErrInvalid
		}
		if !strings.HasPrefix(s, "978") && !strings.HasPrefix(s, "979") {
			return "", ErrInvalid
		}
		return s, nil
	}
	return "", ErrInvalid
}

// To10 переводит ISBN-13 с префиксом 978 в ISBN-10 (у 979 аналога нет).
func To10(isbn13 string) (string, bool) {
	if len(isbn13) != 13 || !strings.HasPrefix(isbn13, "978") {
		return "", false
	}
	core := isbn13[3:12]
	sum := 0
	for i, r := range core {
		sum += int(r-'0') * (10 - i)
	}
	check := (11 - sum%11) % 11
	c := byte('0' + check)
	if check == 10 {
		c = 'X'
	}
	return core + string(c), true
}

func valid10(s string) bool {
	sum := 0
	for i, r := range s {
		var d int
		switch {
		case r == 'X' && i == 9:
			d = 10
		case r >= '0' && r <= '9':
			d = int(r - '0')
		default:
			return false
		}
		sum += d * (10 - i)
	}
	return sum%11 == 0
}

func valid13(s string) bool {
	return ean13Check(s[:12]) == s[12]
}

func ean13Check(first12 string) byte {
	sum := 0
	for i, r := range first12 {
		d := int(r - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return byte('0' + (10-sum%10)%10)
}

func to13(isbn10 string) string {
	core := "978" + isbn10[:9]
	return core + string(ean13Check(core))
}

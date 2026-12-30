// Package format turns numbers into text for people.
package format

import "fmt"

// Thousands writes a whole number with separators, such as 12,500.
func Thousands(n int64) string {
	if n < 0 {
		return "-" + Thousands(-n)
	}
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%s,%03d", Thousands(n/1000), n%1000)
}

// Signed is Thousands with a plus sign in front of a gain, such as +12,500.
func Signed(n int64) string {
	if n > 0 {
		return "+" + Thousands(n)
	}
	return Thousands(n)
}

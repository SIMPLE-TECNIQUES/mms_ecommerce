package store

import "testing"

func TestRupees(t *testing.T) {
	cases := map[int]string{0: "₹0", 999: "₹999", 1000: "₹1,000", 20000: "₹20,000", 118500: "₹1,18,500", 12345678: "₹1,23,45,678", -1500: "-₹1,500"}
	for in, want := range cases {
		if got := rupees(in); got != want {
			t.Errorf("rupees(%d) = %q, want %q", in, got, want)
		}
	}
}

package project

import "testing"

func TestInHundredths(t *testing.T) {
	// Every value with two decimals passes, including those whose binary
	// form times 100 is not a whole number (0.29, 7.55, 16.67).
	for i := 1; i <= 10000; i++ {
		if v := float64(i) / 100; !inHundredths(v) {
			t.Fatalf("%v rejected", v)
		}
	}
	for _, v := range []float64{0.001, 1.005, 16.666, 7.551} {
		if inHundredths(v) {
			t.Errorf("%v accepted", v)
		}
	}
}

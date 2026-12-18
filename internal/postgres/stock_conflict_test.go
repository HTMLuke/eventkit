package postgres

import "testing"

func TestStockShortfallUsesStrictQuantityComparison(t *testing.T) {
	tests := []struct {
		name      string
		needed    int
		available int
		want      int
	}{
		{name: "available exceeds need", needed: 8, available: 9, want: 0},
		{name: "exactly available", needed: 9, available: 9, want: 0},
		{name: "one unit missing", needed: 10, available: 9, want: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := stockShortfall(test.needed, test.available); got != test.want {
				t.Fatalf("stockShortfall(%d, %d) = %d, want %d", test.needed, test.available, got, test.want)
			}
		})
	}
}

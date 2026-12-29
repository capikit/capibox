package resource

import "testing"

// Every kind has its turn when a file is applied: after what it uses.
func TestApplyOrder(t *testing.T) {
	want := map[string]int{"network": 0, "volume": 0, "secret": 0, "config": 0, "registry": 0, "addresses": 0, "image": 1, "build": 1, "firewall": 1,
		"container": 2, "job": 2, "service": 3, "domain": 4}
	for _, k := range Kinds() {
		n, ok := want[k.Name]
		if !ok {
			t.Errorf("%s: say its turn in ApplyOrder, and here", k.Name)
		} else if got := ApplyOrder(k.Name); got != n {
			t.Errorf("%s: %d, want %d", k.Name, got, n)
		}
	}
	if ApplyOrder("Volume") != 0 {
		t.Error("a kind written with a capital")
	}
}

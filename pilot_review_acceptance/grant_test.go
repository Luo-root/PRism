package reviewpilot

import "testing"

func grantedRequests(requested, remaining uint) uint {
	return min(requested, remaining)
}

func TestGrantedRequests(t *testing.T) {
	for _, sample := range []struct {
		requested uint
		remaining uint
		want      uint
	}{
		{requested: 2, remaining: 5, want: 2},
		{requested: 5, remaining: 2, want: 2},
		{requested: 5, remaining: 0, want: 0},
	} {
		if got := grantedRequests(sample.requested, sample.remaining); got != sample.want {
			t.Errorf("grantedRequests(%d, %d) = %d, want %d", sample.requested, sample.remaining, got, sample.want)
		}
	}
}

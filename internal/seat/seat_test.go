package seat

import (
	"testing"
)

// The noop backend gives the seat at once and opens devices directly,
// without logind or seatd, which CI does not have.
func TestNoopSeat(t *testing.T) {
	t.Setenv("LIBSEAT_BACKEND", "noop")
	s, err := Open()
	if err != nil {
		t.Skipf("no noop backend: %v", err)
	}
	defer s.Close()
	if s.Fd() < 0 {
		t.Fatal("no fd to poll")
	}
	ev, err := s.Dispatch(0)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled() || len(ev) == 0 || ev[len(ev)-1] != Enabled {
		t.Fatalf("events %v, enabled %v", ev, s.Enabled())
	}
	if s.Name() == "" {
		t.Fatal("no seat name")
	}
	fd, id, err := s.OpenDevice("/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	s.CloseDevice(fd, id)
}

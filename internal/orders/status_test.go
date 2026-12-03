package orders

import "testing"

func TestCanTransition(t *testing.T) {
	allowed := [][2]Status{
		{New, InTransit},
		{New, Cancelled},
		{New, Problem},
		{InTransit, Ready},
		{InTransit, Problem},
		{Ready, Issued},
		{Ready, Returning},
		{Problem, New},
		{Problem, Returning},
	}
	for _, pair := range allowed {
		if !CanTransition(pair[0], pair[1]) {
			t.Errorf("CanTransition(%q, %q) = false, want true", pair[0], pair[1])
		}
	}

	forbidden := [][2]Status{
		{New, Ready},
		{New, Issued},
		{InTransit, Issued},
		{Ready, New},
		{Issued, New},
		{Issued, Ready},
		{Cancelled, New},
		{Returning, New},
		{Problem, Issued},
	}
	for _, pair := range forbidden {
		if CanTransition(pair[0], pair[1]) {
			t.Errorf("CanTransition(%q, %q) = true, want false", pair[0], pair[1])
		}
	}
}

func TestStatusTerminal(t *testing.T) {
	for _, s := range []Status{Issued, Cancelled, Returning} {
		if !s.IsTerminal() {
			t.Errorf("%q: want terminal", s)
		}
	}
	for _, s := range []Status{New, InTransit, Ready, Problem} {
		if s.IsTerminal() {
			t.Errorf("%q: want not terminal", s)
		}
	}
}

func TestStatusActive(t *testing.T) {
	for _, s := range []Status{New, InTransit, Ready, Problem} {
		if !s.IsActive() {
			t.Errorf("%q: want active", s)
		}
	}
	for _, s := range []Status{Issued, Cancelled, Returning} {
		if s.IsActive() {
			t.Errorf("%q: want not active", s)
		}
	}
}

func TestStatusLabel(t *testing.T) {
	if got := New.Label(); got != "Заявка принята" {
		t.Errorf("New.Label() = %q", got)
	}
	if got := Status("unknown").Label(); got != "unknown" {
		t.Errorf("unknown.Label() = %q", got)
	}
}

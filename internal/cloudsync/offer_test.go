package cloudsync

import (
	"testing"
	"time"
)

// offered is Ana's team with Cira as admin.
func offered(t *testing.T) (w world, ana, cira *person, team, to string) {
	w = fakeWorld(t)
	ana, cira = w.signUp(t, "ana"), w.signUp(t, "cira")
	must(t, ana.teams.Create(t.Context(), "Ops", "Servers", ""))
	ana.sync(t)
	ana.admit(t, cira, "admin", nil)
	ana.sync(t)
	return w, ana, cira, ana.only(t).ID, ana.member(t, cira.email).Account
}

func roles(t *testing.T, ana, cira *person, a, c string) {
	t.Helper()
	ana.sync(t)
	cira.sync(t)
	if x, y := ana.only(t).Role, cira.only(t).Role; x != a || y != c {
		t.Fatalf("ana %s, cira %s, want %s, %s", x, y, a, c)
	}
}

func TestOfferDeclined(t *testing.T) {
	_, ana, cira, team, to := offered(t)
	must(t, ana.teams.Offer(t.Context(), team, to))
	cira.sync(t)
	must(t, cira.teams.DropOffer(t.Context(), team))
	roles(t, ana, cira, "owner", "admin")
	if ana.only(t).Offer != nil {
		t.Fatal("declined, but still there")
	}
	if got, _ := ana.svc.state.offeredTo(team); got != "" {
		t.Fatal("a later yes would still be signed")
	}
}

// Whatever the service says was accepted, this computer signs only for the one chosen on it.
func TestServerCantInventOffer(t *testing.T) {
	w, ana, cira, team, to := offered(t)
	claim := func(account string) {
		w.fake.mu.Lock()
		w.fake.teams[team].offer = &teamOffer{Account: account, Accepted: true, ExpiresAt: time.Now().Unix() + 3600}
		w.fake.mu.Unlock()
	}
	claim(to)
	roles(t, ana, cira, "owner", "admin")

	dato := w.signUp(t, "dato")
	ana.admit(t, dato, "admin", nil)
	ana.sync(t)
	must(t, ana.teams.Offer(t.Context(), team, ana.member(t, dato.email).Account))
	ana.svc.bg.Wait()
	claim(to) // instead of Dato
	roles(t, ana, cira, "owner", "admin")

	// Taken back while the service pretends it wasn't.
	must(t, ana.teams.Offer(t.Context(), team, to))
	must(t, ana.teams.DropOffer(t.Context(), team))
	claim(to)
	roles(t, ana, cira, "owner", "admin")

	// To someone who isn't an admin: nothing to show.
	claim("nobody-in-the-team")
	ana.sync(t)
	if ana.only(t).Offer != nil {
		t.Fatal("shows a senseless offer")
	}
}

// The owner's other computer asks before it finishes an offer it didn't make.
func TestOfferFromAnotherComputer(t *testing.T) {
	w, ana, cira, team, to := offered(t)
	other := w.second(t, ana)
	must(t, other.teams.Offer(t.Context(), team, to))
	other.svc.bg.Wait() // from here on it's switched off, or it would finish by itself
	cira.sync(t)
	must(t, cira.teams.AcceptOffer(t.Context(), team))
	roles(t, ana, cira, "owner", "admin")
	o := ana.only(t).Offer
	if o == nil || o.Here || !o.Accepted || o.Email != cira.email {
		t.Fatalf("offer %+v", o)
	}
	if ana.teams.FinishOffer(t.Context(), team, "someone-else") == nil {
		t.Fatal("handed over to someone who wasn't shown")
	}
	must(t, ana.teams.FinishOffer(t.Context(), team, o.Account))
	roles(t, ana, cira, "admin", "owner")
}

package cloudsync

import (
	"os"
	"strings"
	"testing"
)

func TestWorkEmail(t *testing.T) { workEmailFlow(t, fakeWorld(t)) }

// TestRealWorkEmail runs the same against a running sync service; see TestRealServer.
func TestRealWorkEmail(t *testing.T) {
	url, logPath := os.Getenv("TUXSHELL_SYNC_URL"), os.Getenv("TUXSHELL_SYNC_DEVLOG")
	if url == "" || logPath == "" {
		t.Skip("TUXSHELL_SYNC_URL and TUXSHELL_SYNC_DEVLOG not set")
	}
	workEmailFlow(t, world{url: url, code: func(email string) string { return devCode(t, logPath, email) }})
}

// addEmail proves another address of p.
func (w world) addEmail(t *testing.T, p *person, email string) {
	t.Helper()
	must(t, p.svc.AddEmail(t.Context(), " "+strings.ToUpper(email)+" "))
	if e, err := p.svc.Emails(t.Context()); err != nil || e.Adding != email || len(e.Emails) != 0 {
		t.Fatalf("adding: %+v, %v", e, err)
	}
	code := w.code
	if code == nil {
		code = func(string) string { return w.fake.addCode }
	}
	c := code(email)
	must(t, p.svc.VerifyAddedEmail(t.Context(), c[:3]+" "+c[3:]))
}

// workEmailFlow has two companies: one knows the person by their work address, the other by their account's.
func workEmailFlow(t *testing.T, w world) {
	ctx := t.Context()
	ana, beka, me := w.signUp(t, "ana"), w.signUp(t, "beka"), w.signUp(t, "me")
	work := "work-" + me.email

	must(t, ana.teams.Create(ctx, "First", "Servers", ""))
	ana.sync(t)
	invite := func(boss *person, email string) string {
		t.Helper()
		code, err := boss.teams.Invite(ctx, boss.only(t).ID, email, "member", map[string]int{boss.only(t).Vaults[0].ID: 2})
		must(t, err)
		return code
	}
	approve := func(boss *person, code, email string) {
		t.Helper()
		wait, err := me.teams.Join(ctx, code)
		must(t, err)
		list, err := boss.teams.Invites(ctx, boss.only(t).ID)
		must(t, err)
		if len(list) != 1 || list[0].Problem != "" || list[0].Email != email || list[0].SafetyCode != wait.SafetyCode {
			t.Fatalf("invites %+v", list)
		}
		must(t, boss.teams.Approve(ctx, boss.only(t).ID, list[0].ID, wait.SafetyCode))
		me.sync(t)
		boss.sync(t)
	}

	first := invite(ana, work)
	if _, err := me.teams.Join(ctx, first); err == nil || !strings.Contains(err.Error(), "another email address") {
		t.Fatalf("joined without the address: %v", err)
	}
	if err := me.svc.VerifyAddedEmail(ctx, "12345"); err == nil {
		t.Fatal("took a short code")
	}
	w.addEmail(t, me, work)
	if e, err := me.svc.Emails(ctx); err != nil || !e.Available || len(e.Emails) != 1 || e.Emails[0] != work || e.Adding != "" {
		t.Fatalf("emails %+v, %v", e, err)
	}
	if err := me.svc.AddEmail(ctx, work); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("added twice: %v", err)
	}
	approve(ana, first, work)

	must(t, beka.teams.Create(ctx, "Second", "Servers", ""))
	beka.sync(t)
	approve(beka, invite(beka, me.email), me.email)

	// Each company sees only the address it knows.
	ana.member(t, work)
	beka.member(t, me.email)
	for boss, other := range map[*person]string{ana: me.email, beka: work} {
		for _, m := range boss.only(t).Members {
			if m.Email == other || m.Email == "" {
				t.Fatalf("%s sees %q", boss.email, m.Email)
			}
		}
	}
	if err := me.svc.RemoveEmail(ctx, work); err == nil || !strings.Contains(err.Error(), "team") {
		t.Fatalf("removed an address in use: %v", err)
	}
	must(t, me.teams.Leave(ctx, teamNamed(t, me, "First").ID))
	must(t, me.svc.RemoveEmail(ctx, work))

	// A founder can be known by an added address as well, but only by one that is theirs.
	if err := me.teams.Create(ctx, "Third", "Servers", work); err == nil {
		t.Fatal("made a team with a removed address")
	}
	if e, err := me.svc.Emails(ctx); err != nil || len(e.Emails) != 0 {
		t.Fatalf("emails %+v, %v", e, err)
	}
}

func TestFoundWithWorkEmail(t *testing.T) {
	w := fakeWorld(t)
	me := w.signUp(t, "me")
	w.addEmail(t, me, "boss@corp.example")
	must(t, me.teams.Create(t.Context(), "Ops", "Servers", "boss@corp.example"))
	me.sync(t)
	if m := me.only(t).Members; len(m) != 1 || m[0].Email != "boss@corp.example" || !m[0].Me {
		t.Fatalf("members %+v", m)
	}
}

// A sync service from before the addresses.
func TestEmailsMissing(t *testing.T) {
	w := fakeWorld(t)
	me := w.signUp(t, "me")
	w.fake.noEmails = true
	if e, err := me.svc.Emails(t.Context()); err != nil || e.Available {
		t.Fatalf("%+v, %v", e, err)
	}
}

func teamNamed(t *testing.T, p *person, name string) TeamView {
	t.Helper()
	for _, x := range p.teams.List().Teams {
		if x.Name == name {
			return x
		}
	}
	t.Fatalf("%s isn't in %s", p.email, name)
	return TeamView{}
}

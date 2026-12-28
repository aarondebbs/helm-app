package agent

import (
	"testing"
	"time"

	"helm/internal/proto"
)

func TestKeptScreen(t *testing.T) {
	defer func(f func() (string, bool)) { whoIsHere = f }(whoIsHere)
	user := func(u string) { whoIsHere = func() (string, bool) { return u, u != "" } }
	name := proto.OpenArgs{Keep: "secret"}
	fresh := func() *keptScreen {
		k := &keptScreen{}
		user("dana")
		k.begin(name, func() {}).pause()
		return k
	}
	check := func(what string, k *keptScreen, args proto.OpenArgs, mode string, mine, ask bool) {
		t.Helper()
		if m, a := k.takeOver(args, mode); m != mine || a != ask {
			t.Errorf("%s: mine %v ask %v, want %v %v", what, m, a, mine, ask)
		}
	}
	check("the same name", fresh(), name, ConsentPromptIfPresent, true, false)
	check("another name", fresh(), proto.OpenArgs{Keep: "other"}, ConsentPromptIfPresent, false, true)
	check("no name", fresh(), proto.OpenArgs{}, ConsentPromptIfPresent, false, true)
	check("nothing kept, no name", &keptScreen{}, proto.OpenArgs{}, ConsentPromptIfPresent, false, true)

	k := fresh()
	k.ended = time.Now().Add(-proto.CarryOnFor - time.Second)
	check("too late", k, name, ConsentPromptIfPresent, true, true)

	k = fresh()
	user("sam")
	check("someone else sits there", k, name, ConsentPromptIfPresent, true, true)
	k = fresh()
	user("")
	check("signed out: the sign-in screen", k, name, ConsentPromptIfPresent, true, false)
	check("signed out, always ask", k, name, ConsentAlwaysPrompt, true, true)

	k = &keptScreen{}
	k.begin(proto.OpenArgs{Keep: "secret", ViewOnly: true}, func() {}).pause()
	check("from watching to controlling", k, name, ConsentPromptIfPresent, true, true)

	k = &keptScreen{}
	stopped := false
	old := k.begin(name, func() { stopped = true })
	check("still running", k, name, ConsentPromptIfPresent, true, false)
	if !stopped || !old.replaced() {
		t.Error("the old session was not pushed aside")
	}
	next := k.begin(name, func() {})
	old.forget()
	old.pause()
	if k.name == "" || !k.ended.IsZero() || next.replaced() {
		t.Error("the old session touched the new one")
	}
	next.forget()
	check("ended on purpose", k, name, ConsentPromptIfPresent, false, true)
}

func TestUpdateWaitsForAScreen(t *testing.T) {
	a := &Agent{}
	if a.screenInUse() {
		t.Fatal("in use without a session")
	}
	a.screenMu.Lock()
	run := a.kept.begin(proto.OpenArgs{Keep: "x"}, func() {})
	if !a.screenInUse() {
		t.Fatal("an open screen does not count")
	}
	run.pause()
	a.screenMu.Unlock()
	if !a.screenInUse() {
		t.Fatal("a screen that may go on does not count")
	}
	run.forget()
	if a.screenInUse() {
		t.Fatal("a screen that was closed still counts")
	}
}

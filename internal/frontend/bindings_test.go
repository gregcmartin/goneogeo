package frontend

import (
	"strings"
	"testing"
)

func TestDefaultBindingsAllResolve(t *testing.T) {
	b, problems := newBindings(nil)
	if len(problems) != 0 {
		t.Errorf("default bindings do not resolve: %v", problems)
	}
	for _, a := range Actions {
		if len(b.keys[a]) == 0 {
			t.Errorf("%s has no default binding", a)
		}
	}
}

func TestOverrideReplacesDefault(t *testing.T) {
	b, problems := newBindings(map[string][]string{"p1.a": {"Space"}})
	if len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	if len(b.keys[P1A]) != 1 || b.keys[P1A][0].String() != "Space" {
		t.Errorf("override not applied: %v", b.keys[P1A])
	}
	// Everything else keeps its default.
	if len(b.keys[P1B]) == 0 {
		t.Error("unrelated binding was lost")
	}
}

func TestUnknownKeyIsReportedNotFatal(t *testing.T) {
	b, problems := newBindings(map[string][]string{"p1.a": {"NoSuchKey", "Space"}})
	if len(problems) != 1 || !strings.Contains(problems[0], "NoSuchKey") {
		t.Errorf("expected one report about NoSuchKey, got %v", problems)
	}
	// The valid half of the binding still works.
	if len(b.keys[P1A]) != 1 {
		t.Errorf("valid key should survive: %v", b.keys[P1A])
	}
}

func TestKeyNamesAreLowercaseAndSorted(t *testing.T) {
	n := KeyNames()
	if len(n) < 50 {
		t.Fatalf("only %d key names", len(n))
	}
	for i := range n {
		if n[i] != strings.ToLower(n[i]) {
			t.Errorf("%q is not lowercase", n[i])
		}
		if i > 0 && n[i-1] > n[i] {
			t.Errorf("not sorted at %q", n[i])
		}
	}
}

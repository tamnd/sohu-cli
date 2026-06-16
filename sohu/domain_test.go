package sohu

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring, which need no network.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "sohu" {
		t.Errorf("Scheme = %q, want sohu", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "sohu" {
		t.Errorf("Identity.Binary = %q, want sohu", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	typ, id, err := Domain{}.Classify("world-cup")
	if err != nil || typ != "page" || id != "world-cup" {
		t.Errorf("Classify = (%q, %q, %v), want (page, world-cup, nil)", typ, id, err)
	}
}

func TestClassifyEmpty(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("Classify empty input: want error, got nil")
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("page", "news")
	want := "https://www.sohu.com/news"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "id")
	if err == nil {
		t.Error("Locate unknown type: want error, got nil")
	}
}

// TestHostWiring mounts the driver in a kit Host and checks registration.
func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	got, err := h.ResolveOn("sohu", "sports")
	if err != nil || got.String() != "sohu://page/sports" {
		t.Errorf("ResolveOn = (%q, %v), want sohu://page/sports", got.String(), err)
	}
}

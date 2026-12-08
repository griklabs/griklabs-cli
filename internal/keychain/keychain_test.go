package keychain

import (
	"errors"
	"testing"

	keyring "github.com/zalando/go-keyring"
)

const testKey = "gk_test_fake"

func TestRoundTrip(t *testing.T) {
	keyring.MockInit()
	var s Store
	if _, err := s.Get("a.test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty Get err = %v, want ErrNotFound", err)
	}
	if err := s.Set("a.test", testKey); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("b.test", testKey+"2"); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[string]string{"a.test": testKey, "b.test": testKey + "2"} {
		if got, err := s.Get(d); err != nil || got != want {
			t.Errorf("Get(%s) = %q, %v; want %q", d, got, err, want)
		}
	}
	if err := s.Set("a.test", "gk_test_new"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("a.test"); got != "gk_test_new" {
		t.Errorf("overwrite: got %q", got)
	}
	if err := s.Delete("a.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("a.test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after Delete err = %v, want ErrNotFound", err)
	}
	if got, err := s.Get("b.test"); err != nil || got != testKey+"2" {
		t.Errorf("other domain: %q, %v", got, err)
	}
	if err := s.Delete("a.test"); err != nil {
		t.Errorf("Delete of a missing key: %v", err)
	}
}

func TestLibraryErrorHidden(t *testing.T) {
	keyring.MockInitWithError(errors.New("boom " + testKey))
	var s Store
	calls := map[string]error{
		"Get":    func() error { _, err := s.Get("a.test"); return err }(),
		"Set":    s.Set("a.test", testKey),
		"Delete": s.Delete("a.test"),
	}
	for name, err := range calls {
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s err = %v, want ErrUnavailable", name, err)
		}
		if err != nil && err.Error() != ErrUnavailable.Error() {
			t.Errorf("%s shows %q", name, err)
		}
	}
}

// seam replaces lib for one test.
func seam(t *testing.T, get func(string, string) (string, error), set func(string, string, string) error, del func(string, string) error) {
	t.Helper()
	old := lib
	t.Cleanup(func() { lib = old })
	lib.get, lib.set, lib.delete = get, set, del
}

func TestReadBackFailures(t *testing.T) {
	boom := errors.New("boom " + testKey)
	notFound := func(string, string) (string, error) { return "", keyring.ErrNotFound }
	other := func(string, string) (string, error) { return "gk_other", nil }
	failGet := func(string, string) (string, error) { return "", boom }
	okSet := func(string, string, string) error { return nil }
	okDel := func(string, string) error { return nil }
	missDel := func(string, string) error { return keyring.ErrNotFound }
	tests := []struct {
		name string
		get  func(string, string) (string, error)
		del  func(string, string) error
		op   func(Store) error
		want error
	}{
		{"set not stored", notFound, okDel, func(s Store) error { return s.Set("a.test", testKey) }, ErrUnavailable},
		{"set mismatch", other, okDel, func(s Store) error { return s.Set("a.test", testKey) }, ErrUnavailable},
		{"set read-back error", failGet, okDel, func(s Store) error { return s.Set("a.test", testKey) }, ErrUnavailable},
		{"delete still there", other, okDel, func(s Store) error { return s.Delete("a.test") }, ErrUnavailable},
		{"delete read-back error", failGet, okDel, func(s Store) error { return s.Delete("a.test") }, ErrUnavailable},
		{"delete missing", notFound, missDel, func(s Store) error { return s.Delete("a.test") }, nil},
		{"delete error", notFound, func(string, string) error { return boom }, func(s Store) error { return s.Delete("a.test") }, ErrUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seam(t, tt.get, okSet, tt.del)
			if err := tt.op(Store{}); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	keyring.MockInit()
	var s Store
	if err := s.Set("a.test", testKey); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(checkUser); !errors.Is(err, ErrNotFound) {
		t.Errorf("dummy entry left behind: %v", err)
	}
	if got, err := s.Get("a.test"); err != nil || got != testKey {
		t.Errorf("real entry: %q, %v", got, err)
	}
}

func TestCheckFailures(t *testing.T) {
	boom := errors.New("boom")
	notFound := func(string, string) (string, error) { return "", keyring.ErrNotFound }
	other := func(string, string) (string, error) { return "other", nil }
	stored := func(string, string) (string, error) { return "check", nil }
	okSet := func(string, string, string) error { return nil }
	okDel := func(string, string) error { return nil }
	tests := []struct {
		name string
		get  func(string, string) (string, error)
		set  func(string, string, string) error
		del  func(string, string) error
	}{
		{"write fails", stored, func(string, string, string) error { return boom }, okDel},
		{"read-back fails", notFound, okSet, okDel},
		{"read-back differs", other, okSet, okDel},
		{"delete fails", stored, okSet, func(string, string) error { return boom }},
		{"delete not effective", stored, okSet, okDel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seam(t, tt.get, tt.set, tt.del)
			if err := (Store{}).Check(); !errors.Is(err, ErrUnavailable) {
				t.Errorf("err = %v, want ErrUnavailable", err)
			}
		})
	}
}

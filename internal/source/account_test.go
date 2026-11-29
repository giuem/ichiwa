package source

import (
	"strings"
	"testing"
)

func TestDecodeAccount(t *testing.T) {
	a, err := DecodeAccount([]byte(`null`), true, CleanOptions{})
	if a != nil || err != nil {
		t.Fatalf("null = %v, %v", a, err)
	}
	if _, err := DecodeAccount([]byte(`null`), false, CleanOptions{}); CodeOf(err) != ErrPlugin {
		t.Errorf("null not allowed: %v", err)
	}
	long := strings.Repeat("名", MaxAccountNameRunes+5)
	a, err = DecodeAccount([]byte(`{"id":12,"name":" `+long+`\n","image":"javascript:x"}`), true, CleanOptions{})
	if err != nil || a.ID != "12" || len([]rune(a.Name)) != MaxAccountNameRunes || a.Image != "" {
		t.Fatalf("account = %+v, %v", a, err)
	}
	for _, raw := range []string{`{"name":"a"}`, `{"id":"a"}`, `{"id":"a","name":"  "}`, `[]`} {
		if _, err := DecodeAccount([]byte(raw), true, CleanOptions{}); CodeOf(err) != ErrPlugin {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if !Is(NewError(ErrSignIn, "", nil), ErrSignIn) || DefaultMessage(ErrSignIn) == "" {
		t.Error("signIn code")
	}
}

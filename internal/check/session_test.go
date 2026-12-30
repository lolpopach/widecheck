package check

import (
	"strings"
	"testing"

	"github.com/lolpopach/widecheck/internal/term"
)

// The ASCII text must be one that a program could treat like the real one.
func TestControlTextHasTheSameShape(t *testing.T) {
	for text, want := range map[string]string{
		"README를": "READMEa", "ＡＢＣ１２３": "ABC123", "테스트 실행": "abc de", "报错了，怎么办？": "abcdefgh", "가a나": "bac", "𠮷野家": "abc",
	} {
		u := term.Clusters(text)
		if got := strings.Join(ascii(u), ""); got != want {
			t.Errorf("%s became %s, want %s", text, got, want)
		}
		if n := len(long(u)); n != len(text) {
			t.Errorf("%s: %d letters for %d bytes", text, n, len(text))
		}
	}
}

func TestLocale(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want bool
	}{
		{[]string{"LANG=en_US.UTF-8"}, true},
		{[]string{"LANG=en_US.utf8"}, true},
		{[]string{"LC_CTYPE=UTF-8"}, true},
		{[]string{"LANG=C", "LC_ALL=C.UTF-8"}, true},
		{[]string{"LANG=en_US.UTF-8", "LC_ALL=C"}, false},
		{[]string{"LANG=en_US.UTF-8", "LC_ALL="}, true},
		{[]string{"LANG=ko_KR.eucKR"}, false},
		{[]string{"NOTE=UTF-8"}, false},
		{nil, false},
	} {
		if got := utf8Locale(c.env); got != c.want {
			t.Errorf("%v: %v", c.env, got)
		}
	}
	if fallbackLocale("linux") != "C.UTF-8" || fallbackLocale("darwin") != "en_US.UTF-8" {
		t.Error("fallback")
	}
}

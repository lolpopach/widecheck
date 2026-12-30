package check

import "testing"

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

package cs2dl

import "testing"

func TestDecode(t *testing.T) {
	// Códigos de partidas Premier de verdade e o id do resultado que o CS2 pôs no nome da demo
	// (match730_003860042651155824767_….dem).
	cases := []struct {
		code           string
		match, outcome uint64
		token          uint16
	}{
		{"CSGO-MHjd2-YEVuQ-SFpid-bvr5e-CY5dK", 3860038171504935063, 3860042651155824767, 29358},
		{"CSGO-EcWb4-PtGNp-vsWeM-xsEpN-ObCRE", 3860059057930895428, 3860062193257021544, 13693},
	}
	for _, c := range cases {
		m, o, tk, err := Decode(c.code)
		if err != nil || m != c.match || o != c.outcome || tk != c.token {
			t.Errorf("%s: %d %d %d %v", c.code, m, o, tk, err)
		}
	}
	for _, bad := range []string{"", "CSGO-aaaa-aaaaa-aaaaa-aaaaa-aaaaa", "CSGO-aaaaa-aaaaa-aaaaa-aaaaa-aaaa0", "csgo_download_match x; quit"} {
		if _, _, _, err := Decode(bad); err == nil {
			t.Errorf("%q passou", bad)
		}
	}
}

package core

import "testing"

func TestWhichAddressesAProviderVouchesFor(t *testing.T) {
	const microsoft, other = "https://login.microsoftonline.com/0f0f/v2.0", "https://id.example.com"
	for _, c := range []struct {
		issuer string
		who    ssoClaims
		want   string
	}{
		{googleIssuer, ssoClaims{Email: "Mira@Shop.example", Verified: true, Domain: "shop.example"}, "mira@shop.example"},
		{googleIssuer, ssoClaims{Email: "mira@gmail.com", Verified: true}, "mira@gmail.com"},
		// A Google account that somebody opened with an address from elsewhere.
		{googleIssuer, ssoClaims{Email: "mira@shop.example", Verified: true}, ""},
		{googleIssuer, ssoClaims{Email: "mira@gmail.com.shop.example", Verified: true}, ""},
		{googleIssuer, ssoClaims{Email: "mira@gmail.com"}, ""},
		{microsoft, ssoClaims{Email: "mira@shop.example"}, "mira@shop.example"},
		{microsoft, ssoClaims{Username: "mira@shop.example"}, "mira@shop.example"},
		{microsoft, ssoClaims{Email: "mira@shop.example", Verified: false}, ""},
		{other, ssoClaims{Email: "mira@shop.example", Verified: "true"}, "mira@shop.example"},
		{other, ssoClaims{Email: "mira@shop.example"}, ""},
		{other, ssoClaims{Email: "mira@shop.example", Verified: "false"}, ""},
		// Elsewhere people pick their own user name, so it proves nothing.
		{other, ssoClaims{Username: "mira@shop.example", Verified: true}, ""},
	} {
		if got := c.who.address(c.issuer); got != c.want {
			t.Errorf("%s %+v: got %q, want %q", c.issuer, c.who, got, c.want)
		}
	}
}

func TestLinksStayOnThisSite(t *testing.T) {
	for to, want := range map[string]string{
		"/requests/1?tab=a": "/requests/1?tab=a", "/": "/", "": "/", "requests": "/", "//evil.example": "/", "/\\evil.example": "/",
		"/%2Fevil.example": "/", "/%5Cevil.example": "/", "https://evil.example/": "/", "javascript:alert(1)": "/", "/a#b": "/a",
	} {
		if got := localPath(to); got != want {
			t.Errorf("%q became %q, want %q", to, got, want)
		}
	}
}

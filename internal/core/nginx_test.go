package core

import "testing"

func TestNginxTLSModeValid(t *testing.T) {
	for _, m := range []NginxTLSMode{NginxTLSNone, NginxTLSCertbot, NginxTLSWildcard} {
		if !m.Valid() {
			t.Errorf("%q must be valid", m)
		}
	}
	for _, m := range []NginxTLSMode{"", "acme", "CERTBOT"} {
		if m.Valid() {
			t.Errorf("%q must be invalid", m)
		}
	}
}

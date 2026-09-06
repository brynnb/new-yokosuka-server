package contentfilter

import "testing"

func TestExplicitChatRejectsObfuscationWithoutSubstringMatches(t *testing.T) {
	for _, text := range []string{"can i have some of your cum ryo-san", "i like to suck cok", "just busted a load into my sister again", "shes full of my load", "c.u.m", "c u m", "cuuuum", "c\u200bum", "ＣＵＭ", "c.u.m.shot"} {
		if RejectChat(text) == "" {
			t.Errorf("explicit message accepted: %q", text)
		}
	}
	for _, text := range []string{"Hi :)", ":)))))))))))", "wtf", "XD", ".", "stuck/", "my sister plays Shenmue", "load the map", "the truck is full of cargo", "rub in a counter clockwise circle", "my throat is dry", "cucumber", "cumulative", "circumstance", "document", "succumb", "cockpit", "Scunthorpe", "Dickson", "Hancock", "summa cum laude", "suck at darts", "sex education", "cream pie recipe"} {
		if RejectChat(text) != "" {
			t.Errorf("innocent message rejected: %q", text)
		}
	}
}

func TestOffensiveNamesLeaveSillyAndInnocentNamesAlone(t *testing.T) {
	for _, name := range []string{"Creampiedmysister", "Inesanpu-ssy", "Cumdump", "f.u.c.k.face"} {
		if !OffensiveName(name) || NameAllowed(name) {
			t.Errorf("offensive name allowed: %q", name)
		}
	}
	for _, name := range []string{"Chiiiiiiiiiiiiiiiiii", "Big Boi", "Murai", "Nahuel", "Pizza", "Scunthorpe", "Dickson", "Hancock", "Cumberland", "Classical"} {
		if OffensiveName(name) || !NameAllowed(name) {
			t.Errorf("innocent name rejected: %q", name)
		}
	}
}

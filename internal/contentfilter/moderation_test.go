package contentfilter

import "testing"

func TestAutomaticSilentIPTriggersAreWholeWords(t *testing.T) {
	for _, text := range []string{"coochie", "COOCHIE", "c.o.o.c.h.i.e", "c o o c h i e", "c00chie", "cooochie", "my coochie"} {
		if !TriggersSilentIP(text) || RejectChat(text) == "" {
			t.Errorf("missing coochie chat coverage: %q", text)
		}
	}
	for _, text := range []string{"coochieville", "scoochie", "scooch over", "my sister plays Shenmue"} {
		if TriggersSilentIP(text) || RejectChat(text) != "" {
			t.Errorf("partial word triggered coochie moderation: %q", text)
		}
	}
	for _, text := range []string{"pussy", "P.U.S.S.Y", "p u s s y", "pu55y", "cuuuum", "c\u200bum", "anal", "rectum", "coochie", "creampie", "nigger", "n i g g e r", "niggas"} {
		if !TriggersSilentIP(text) {
			t.Errorf("missing trigger: %q", text)
		}
	}
	for _, text := range []string{"analysis", "analyst", "analog", "canal", "cumulative", "cucumber", "document", "succumb", "summa cum laude", "pussycat", "Scunthorpe", "Dickson", "my sister plays this", "load the map", "cream pie recipe", "wtf", "fuck this quest"} {
		if TriggersSilentIP(text) {
			t.Errorf("innocent automatic trigger: %q", text)
		}
	}
}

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
	for _, name := range []string{"Creampiedmysister", "Inesanpu-ssy", "Cumdump", "f.u.c.k.face", "Coochie", "Mysisterscoochie", "C00chie", "Coo-chie", "Cooochie"} {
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

func TestShortNameTermsRespectWholeWords(t *testing.T) {
	for _, name := range []string{
		"Ass", "ASS", "Big Ass", "Ass-Man", "A-s-s", "a.s.s", "a s s", "A55", "Ａｓｓ", "A\u200bss", "Aassss",
		"Asses", "Arse", "Shit", "Shits", "Shitty", "Cock", "Cocks", "Tits", "Boob", "Boobs",
		"Anus", "Penis", "Vagina", "Anal", "Rectum", "Rectums", "Porn", "Cunt", "C-u-nt", "Cunts",
	} {
		if !OffensiveName(name) || NameAllowed(name) || PublicName(name) != "Player" {
			t.Errorf("offensive whole-word name allowed or displayed: %q", name)
		}
	}
	for _, name := range []string{
		"Assumption", "Assume", "Assessment", "Cassidy", "Classical", "Brass", "Bass", "Sassy", "Manassas",
		"Shitara", "Dick", "Dickson", "Hancock", "Cockburn", "Titus", "Peniston", "Arsenal",
		"Analyst", "Analog", "Canal", "Scunthorpe", "Cumberland", "Pornchai",
	} {
		if OffensiveName(name) || !NameAllowed(name) || PublicName(name) != name {
			t.Errorf("innocent longer word or real name rejected: %q", name)
		}
	}
}

func TestNewNameOnlyTermsDoNotExpandChatShadowBans(t *testing.T) {
	for _, message := range []string{"ass", "arse", "shit", "cock", "tits", "boobs", "anus", "penis", "vagina", "porn"} {
		if TriggersSilentIP(message) || RejectChat(message) != "" {
			t.Errorf("name-only addition changed explicit chat policy: %q", message)
		}
	}
}

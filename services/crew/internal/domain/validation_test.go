package domain

import (
	"strings"
	"testing"
)

func TestCrewMemberNormalize(t *testing.T) {
	member := CrewMember{FirstName: " Kim ", LastName: "Test", Email: "kim@example.test", Skills: []string{" Rigging", "rigging", "", "Ton"}}
	if err := member.Normalize(); err != nil {
		t.Fatal(err)
	}
	if member.FirstName != "Kim" || member.Role != "technician" || strings.Join(member.Skills, ",") != "Rigging,Ton" {
		t.Fatalf("not normalized: %+v", member)
	}
	for name, change := range map[string]func(*CrewMember){
		"name fehlt":        func(m *CrewMember) { m.LastName = "  " },
		"name zu lang":      func(m *CrewMember) { m.FirstName = strings.Repeat("ä", 256) },
		"nullzeichen":       func(m *CrewMember) { m.Notes = "a\x00b" },
		"e-mail":            func(m *CrewMember) { m.Email = "kim" },
		"negativer satz":    func(m *CrewMember) { m.HourlyRate = -1 },
		"satz zu hoch":      func(m *CrewMember) { m.HourlyRate = maxHourlyRate + 1 },
		"zu viele skills":   func(m *CrewMember) { m.Skills = make([]string, maxSkills+1) },
		"skill zu lang":     func(m *CrewMember) { m.Skills = []string{strings.Repeat("x", 101)} },
		"telefon zu lang":   func(m *CrewMember) { m.Phone = strings.Repeat("1", 101) },
		"rolle zu lang":     func(m *CrewMember) { m.Role = strings.Repeat("r", 101) },
		"notiz zu lang":     func(m *CrewMember) { m.Notes = strings.Repeat("n", maxNoteLength+1) },
		"ungültiges utf-8":  func(m *CrewMember) { m.LastName = "\xff" },
		"e-mail mit namen":  func(m *CrewMember) { m.Email = "Kim <kim@example.test>" },
		"nachname zu lang":  func(m *CrewMember) { m.LastName = strings.Repeat("n", 256) },
		"e-mail zu lang":    func(m *CrewMember) { m.Email = strings.Repeat("e", 250) + "@example.test" },
		"vorname nur leer":  func(m *CrewMember) { m.FirstName = "\t" },
		"skill nullzeichen": func(m *CrewMember) { m.Skills = []string{"\x00"} },
	} {
		broken := member
		change(&broken)
		if broken.Normalize() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestQualificationNormalize(t *testing.T) {
	good := CrewQualification{Name: "Staplerschein", IssuedAt: "2026-01-01", ExpiresAt: "2028-01-01"}
	if err := good.Normalize(); err != nil {
		t.Fatal(err)
	}
	for _, broken := range []CrewQualification{{}, {Name: "x", IssuedAt: "01.01.2026"}, {Name: "x", IssuedAt: "2026-02-01", ExpiresAt: "2026-01-01"}} {
		if broken.Normalize() == nil {
			t.Errorf("accepted %+v", broken)
		}
	}
}

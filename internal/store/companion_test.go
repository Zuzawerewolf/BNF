package store

import "testing"

func TestBotName(t *testing.T) {
	if !botName("MiiBot") || !botName("cs bot") || botName("Dot.") || botName("Both") || botName("Abbot") {
		t.Fatal("o filtro tem que pegar bot solto ou camelCase e deixar nome de gente")
	}
}

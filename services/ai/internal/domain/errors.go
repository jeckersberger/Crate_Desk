package domain

import "errors"

var (
	ErrPredictionNotFound = errors.New("ai prediction not found")
	ErrSuggestionNotFound = errors.New("ai suggestion not found")
	ErrTypeRequired       = errors.New("type is required")
	ErrTitleRequired      = errors.New("title is required")
	ErrAIDisabled         = errors.New("KI-Funktionen sind deaktiviert")
	ErrOllamaUnavailable  = errors.New("Ollama-Server nicht erreichbar")
	ErrUnusableAnswer     = errors.New("Die KI-Antwort war nicht auswertbar")
	ErrNoCandidates       = errors.New("Es gibt keine Geräte für einen Vorschlag. Bitte zuerst Geräte anlegen.")
	ErrProjectIDRequired  = errors.New("Bitte ein Projekt auswählen.")
)

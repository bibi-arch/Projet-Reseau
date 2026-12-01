/**
 * @file responses.go
 * @author Bibiane Gagné-Caron
 * @brief Structures des réponses JSON.
 */

package models

type Response struct {
	Success   bool                `json:"success"`
	DeckID    string              `json:"deck_id"`
	Shuffled  *bool               `json:"shuffled,omitempty"`
	Remaining int                 `json:"remaining"`
	Cards     []Card              `json:"cards,omitempty"`
	Piles     map[string]PileInfo `json:"piles,omitempty"`
}

type PileInfo struct {
	Remaining int `json:"remaining"`
	// omitzero pour afficher "cards": [] quand la pile est vide.
	Cards []Card `json:"cards,omitzero"`
}

type ErrorResponse struct {
	Success bool   `json:"success"`
	DeckID  string `json:"deck_id"`
	Error   string `json:"error"`
}

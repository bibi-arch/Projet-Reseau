package models

import "errors"

var (
	//Erreurs de Deck
	ErrDeckNotFound  = errors.New("Deck not found")
	ErrNotEnoughCards = errors.New("Not enough cards remaining")
	ErrDeckEmpty = errors.New("Deck is empty")
	//Erreurs de Cartes
	ErrInvalidCardCode = errors.New("Invalid card code")
	ErrCardNotFoundInPile = errors.New("Card not found in pile")
	ErrDuplicateCardInRequest = errors.New("Duplicate card in request")
	ErrCardNotFoundInDeck = errors.New("Card not found in deck")
	//Erreurs de Pile
	ErrPileNotFound = errors.New("Pile not found")
	ErrPileEmpty = errors.New("Pile is empty")
	ErrPileOperationNotAllowed = errors.New("Pile operation not supported with multiple decks")
	//Erreurs System
	ErrDatabase = errors.New("Database error")
	ErrInternalServer = errors.New("Internal server error")
	ErrRequestTimeout = errors.New("Request timeout")
	//Erreurs de paramètres
	ErrInvalidParameter = errors.New("Invalid parameter")
	ErrParameterOutOfRange = errors.New("Parameter out of range")
)
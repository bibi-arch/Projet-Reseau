/**
 * @file errors.go
 * @author Bibiane Gagné-Caron
 * @brief Erreurs sentinelles de l'API.
 */

package models

import "errors"

var (
	//Erreurs de Deck
	ErrDeckNotFound   = errors.New("deck not found")
	ErrNotEnoughCards = errors.New("not enough cards remaining")
	ErrDeckEmpty      = errors.New("deck is empty")
	//Erreurs de Cartes
	ErrInvalidCardCode         = errors.New("invalid card code")
	ErrCardNotFoundInPile      = errors.New("card not found in pile")
	ErrDuplicateCardsInRequest = errors.New("duplicate cards in request")
	ErrCardNotFoundInDeck      = errors.New("card not found in deck")
	//Erreurs de Pile
	ErrPileNotFound             = errors.New("pile not found")
	ErrPileEmpty                = errors.New("pile is empty")
	ErrPileOperationsNotAllowed = errors.New("pile operations not supported with multiple decks")
	//Erreurs System
	ErrDatabase       = errors.New("database error")
	ErrInternalServer = errors.New("internal server error")
	ErrRequestTimeout = errors.New("request timeout")
	//Erreurs de paramètres
	ErrInvalidParameter    = errors.New("invalid parameter")
	ErrParameterOutOfRange = errors.New("parameter out of range")
)

var apiErrors = []error{
	ErrDeckNotFound, ErrNotEnoughCards, ErrDeckEmpty,
	ErrInvalidCardCode, ErrCardNotFoundInPile, ErrDuplicateCardsInRequest, ErrCardNotFoundInDeck,
	ErrPileNotFound, ErrPileEmpty, ErrPileOperationsNotAllowed,
	ErrDatabase, ErrInternalServer, ErrRequestTimeout,
	ErrInvalidParameter, ErrParameterOutOfRange,
}

// IsAPIError indique si err est une des erreurs prévues par l'API.
//
// Paramètres :
//   - err : l'erreur à vérifier
//
// Retour : true si c'est une erreur de l'API.
func IsAPIError(err error) bool {
	for _, e := range apiErrors {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

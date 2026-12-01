/**
 * @file schema.go
 * @author Bibiane Gagné-Caron
 * @brief Schéma de la base de données (tables et index).
 */

package database

const schema = `
CREATE TABLE IF NOT EXISTS decks (
    id TEXT PRIMARY KEY,
    deck_count INTEGER NOT NULL DEFAULT 1 CHECK (deck_count >= 1),
    shuffled INTEGER NOT NULL DEFAULT 0,
    jokers_enabled INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cards (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    deck_id TEXT NOT NULL,
    code TEXT NOT NULL,
    value TEXT NOT NULL,
    suit TEXT NOT NULL,
    position INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'deck' CHECK (state IN ('deck', 'drawn')),
    FOREIGN KEY (deck_id) REFERENCES decks(id)
);

-- Index pour la pige.
CREATE INDEX IF NOT EXISTS idx_cards_pige ON cards(deck_id, state, position);

-- Index pour retrouver une carte par son code (piles, retour).
CREATE INDEX IF NOT EXISTS idx_cards_code ON cards(deck_id, code);

CREATE TABLE IF NOT EXISTS piles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    deck_id TEXT NOT NULL,
    name TEXT NOT NULL,
    UNIQUE(deck_id, name),
	FOREIGN KEY (deck_id) REFERENCES decks(id)
);

CREATE INDEX IF NOT EXISTS idx_piles_deck_id ON piles(deck_id);

CREATE TABLE IF NOT EXISTS pile_cards (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
	pile_id INTEGER NOT NULL,
	card_id INTEGER NOT NULL UNIQUE,
	position INTEGER NOT NULL,
	FOREIGN KEY (pile_id) REFERENCES piles(id),
	FOREIGN KEY (card_id) REFERENCES cards(id)
);

CREATE INDEX IF NOT EXISTS idx_pile_cards_pile_id ON pile_cards(pile_id);
CREATE INDEX IF NOT EXISTS idx_pile_cards_pile_position ON pile_cards(pile_id, position);

CREATE TABLE IF NOT EXISTS historique (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
    request_id TEXT NOT NULL,
    operation TEXT NOT NULL,
    deck_id TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_historique_deck_id ON historique(deck_id);
`

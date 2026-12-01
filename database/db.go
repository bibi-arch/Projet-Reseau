/**
 * @file db.go
 * @author Bibiane Gagné-Caron
 * @brief Ouverture de la base SQLite (WAL, options de connexion) et création du schéma.
 */

package database

import (
	"database/sql"
	"errors"
	"fmt"

	_ "github.com/mattn/go-sqlite3"
)

// InitDB ouvre la base SQLite, configure les connexions et crée le schéma.
//
// Paramètres :
//   - dbPath : chemin du fichier SQLite
//   - readers : nombre de workers lecteurs (pour le nombre de connexions)
//
// Retour : la base ouverte, ou une erreur.
func InitDB(dbPath string, readers int) (*sql.DB, error) {
	// Options appliquées à chaque connexion.
	dsn := fmt.Sprintf("file:%s?_foreign_keys=on&_synchronous=NORMAL&_txlock=immediate", dbPath)

	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Une connexion par lecteur, plus l'écrivain.
	db.SetMaxOpenConns(readers + 1)
	db.SetMaxIdleConns(readers + 1)
	db.SetConnMaxLifetime(0)

	// Ping pour vérifier que la base est accessible.
	if err := db.Ping(); err != nil {
		return nil, closeWithError(db, fmt.Errorf("failed to connect to database: %w", err))
	}

	// Lectures parallèles pendant une écriture.
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, closeWithError(db, fmt.Errorf("failed to set WAL mode: %w", err))
	}

	if _, err := db.Exec(schema); err != nil {
		return nil, closeWithError(db, fmt.Errorf("failed to create schema: %w", err))
	}

	return db, nil
}

// closeWithError ferme la base et garde l'erreur d'origine.
//
// Paramètres :
//   - db : la base à fermer
//   - err : l'erreur d'origine
//
// Retour : l'erreur d'origine, avec l'erreur de fermeture s'il y en a une.
func closeWithError(db *sql.DB, err error) error {
	if closeErr := db.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return err
}

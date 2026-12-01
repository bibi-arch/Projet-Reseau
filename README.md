# TP1 - API de cartes à jouer en Go

Ce projet est une reproduction en Go de [Deck of Cards API](https://deckofcardsapi.com). J'ai gardé les mêmes endpoints et le même format JSON que l'API originale. La seule différence est que les valeurs des cartes sont en français (`AS`, `VALET`, `REINE`, `ROI`, et `PIQUE`, `COEUR`, `CARREAU`, `TREFLE` pour les couleurs).

Comme demandé dans l'énoncé, j'utilise seulement la bibliothèque standard de Go, sauf pour le pilote SQLite (`github.com/mattn/go-sqlite3`).

## Ce qu'il faut pour le faire marcher

- Go 1.25 ou plus récent
- Un compilateur C (gcc) dans le `PATH` et `CGO_ENABLED=1`, parce que le pilote SQLite est écrit en C. Sous Windows avec TDM-GCC, il faut aussi faire `go env -w CGO_CFLAGS="-O2 -g -D_WIN32_WINNT=0x0601"` (voir la section Problèmes rencontrés plus bas).

Attention : la première compilation avec `-race` recompile SQLite au complet et peut prendre plus d'une minute sans rien afficher. Ça a l'air bloqué, mais ça ne l'est pas.

## Lancer le serveur

```bash
go run -race main.go
```

Par défaut, le serveur écoute sur `http://localhost:8080`. On peut changer quelques options :

| Option | Par défaut | À quoi ça sert |
|---|---|---|
| `-addr` | `:8080` | adresse d'écoute |
| `-base-url` | `http://localhost:8080` | début des URL d'images dans les réponses |
| `-db` | `deck.db` | fichier SQLite (créé s'il n'existe pas) |
| `-readers` | `3` | nombre de workers lecteurs (entre 1 et 3) |
| `-timeout` | `2s` | temps maximum pour une requête |
| `-static` | `static/img/SVG` | dossier où sont les images SVG |

Pour arrêter le serveur, on fait `Ctrl+C`. L'arrêt se fait proprement : le serveur finit d'abord les requêtes en cours, puis attend les goroutines d'historique, puis ferme le worker pool et enfin la base.

## Exemples

```bash
curl "http://localhost:8080/api/deck/new/"                                   # deck pas mélangé
curl "http://localhost:8080/api/deck/new/shuffle/?deck_count=6"              # 6 paquets mélangés
curl "http://localhost:8080/api/deck/new/?jokers_enabled=true"               # avec les jokers (X1, X2)
curl "http://localhost:8080/api/deck/new/shuffle/?cards=AS,2S,KS,AD,2D,KD"   # deck partiel
curl "http://localhost:8080/api/deck/new/draw/?count=2"                      # crée, mélange et pige d'un coup

# remplacer <deck_id> par le deck_id reçu
curl "http://localhost:8080/api/deck/<deck_id>/draw/?count=3"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/add/?cards=AS,2S"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/list/"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/shuffle/"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/draw/?count=1"   # dessus de la pile (pareil que /draw/top/)
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/draw/bottom/"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/draw/random/"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/draw/?cards=2S"
curl "http://localhost:8080/api/deck/<deck_id>/pile/discard/return/"
curl "http://localhost:8080/api/deck/<deck_id>/return/?cards=AS"
curl "http://localhost:8080/api/deck/<deck_id>/shuffle/?remaining=true"

curl http://localhost:8080/static/img/AS.svg
curl http://localhost:8080/static/img/back.svg
```

### Quelques détails sur le comportement

- L'ordre des cartes est décidé à la création du deck et à chaque mélange, puis il est sauvegardé dans la base. Quand on pige, on prend toujours les cartes du dessus. Une carte qu'on retourne au deck va en dessous.
- Une pile est créée la première fois qu'on l'utilise. On peut seulement y mettre une carte qui a déjà été pigée. Si la carte était dans une autre pile, elle est déplacée.
- `/shuffle/` remet d'abord dans le deck toutes les cartes pigées et celles des piles avant de mélanger. Avec `?remaining=true`, seules les cartes encore dans le deck sont mélangées.
- `/return/` sans `cards` remet les cartes pigées qui ne sont dans aucune pile. Avec `cards`, ça remet les cartes demandées, même si elles sont dans une pile.
- Pour un deck partiel, `cards` remplace `deck_count` et `jokers_enabled`.
- `deck_count` doit être entre 1 et 20 et `count` entre 1 et 1080. Sinon, on reçoit `"Parameter out of range"`.

## Erreurs

Toutes les erreurs ont la forme `{"success": false, "deck_id": "...", "error": "..."}`.

| Message | Code | Quand |
|---|---|---|
| `Deck not found` | 404 | le `deck_id` n'existe pas |
| `Pile not found` | 404 | la pile n'a jamais été créée |
| `Card not found in deck` | 404 | la carte n'existe pas dans ce deck (deck partiel) |
| `Card not found in pile` | 404 | la carte demandée n'est pas dans la pile |
| `Not enough cards remaining` | 400 | `count` est plus grand que le nombre de cartes du deck ou de la pile |
| `Deck is empty` | 400 | on pige dans un deck vide |
| `Pile is empty` | 400 | on pige dans une pile vide |
| `Pile operations not supported with multiple decks` | 400 | on utilise une pile sur un deck avec `deck_count > 1` |
| `Invalid card code` | 400 | code de carte invalide (ex. `99Z`) |
| `Duplicate cards in request` | 400 | le même code est deux fois dans `cards` |
| `Invalid parameter` | 400 | paramètre manquant ou mal écrit, ou carte pas encore pigée qu'on veut mettre dans une pile |
| `Parameter out of range` | 400 | valeur en dehors des limites |
| `Database error` | 500 | erreur de SQLite |
| `Internal server error` | 500 | panique attrapée par le middleware |
| `Request timeout` | 503 | le worker pool n'a pas répondu à temps |

## Tests

```bash
go test -race ./...                       # tous les tests avec le détecteur de race conditions
go test -race ./handlers -run TestLoad -v # test de charge, affiche les requêtes par seconde
go test -run '^$' -bench . ./database     # benchmarks
gofmt -l . && go vet ./...
```

Voici quels tests couvrent chaque exigence de l'énoncé :

| Exigence | Tests |
|---|---|
| Race conditions | toute la suite roule avec `-race`, en particulier `TestDeckCacheConcurrentAccess` et `TestRequestIDUnique` |
| 52 piges en même temps sur un deck pas mélangé | `TestConcurrentDraw52` (directement sur le pool) et `TestConcurrentDraw52HTTP` (par HTTP) |
| 100+ requêtes en même temps sans perdre de cartes | `TestLoadSameDeck` (300 requêtes HTTP), `TestConcurrentDrawIntegrity`, `TestConcurrentPileIntegrity` |
| Timeout | `TestRequestTimeout` (écrivain bloqué, on reçoit 503) et `TestWorkerPoolTimeout` (worker lent) |
| Isolation entre decks | `TestIsolationHTTP`, `TestDeckIsolation` |
| Arrêt propre | `TestWorkerPoolClose` |
| Erreurs avec `httptest` | `TestErrors`, `TestCardNotFoundInPileDraw` |
| Benchmarks | `BenchmarkDraw`, `BenchmarkDrawParallel`, `BenchmarkNewDeck` |

### Résultats

J'ai fait les mesures sur mon ordinateur : AMD Ryzen 7 7800X3D (8 cœurs, 16 fils), Windows 11, Go 1.25.0.

**Rapport de `go test -race`** (`go test -race -count=1 ./...`, le 30 novembre 2026) :

```
?   	Projet_Reseau	[no test files]
ok  	Projet_Reseau/database	1.976s
ok  	Projet_Reseau/handlers	2.306s
?   	Projet_Reseau/models	[no test files]
ok  	Projet_Reseau/utils	1.183s
```

Avec `-v`, on voit que les 41 tests passent (136 en comptant les sous-tests). Il n'y a aucun échec et aucun `WARNING: DATA RACE`. `-count=1` force Go à relancer les tests au lieu de réutiliser les résultats en cache.

**Test de charge** (`TestLoadSameDeck`) : 300 requêtes `draw/?count=1` envoyées en même temps sur le même deck de 6 paquets. Les requêtes passent par toute la chaîne (HTTP, middlewares, pool, SQLite et écriture de l'historique). J'ai mesuré la durée totale avec `time.Now()` et `time.Since()`.

| Mode | Durée | Requêtes par seconde |
|---|---|---|
| sans `-race` (3 essais) | 62 à 64 ms | **4 700 à 4 850 req/s** |
| avec `-race` | 131 ms | 2 290 req/s |

Le détecteur de race conditions ralentit beaucoup le programme, c'est pour ça que le résultat avec `-race` est à peu près deux fois plus lent.

**Benchmarks** (`go test -bench . -benchmem ./database`, sans `-race`) :

```
BenchmarkDraw-16            13455     88041 ns/op    4294 B/op    117 allocs/op
BenchmarkDrawParallel-16     9194    139328 ns/op    7984 B/op    202 allocs/op
BenchmarkNewDeck-16          3540    425620 ns/op   29029 B/op    434 allocs/op
```

Une pige prend donc environ 88 µs avec la transaction. `BenchmarkDrawParallel` est plus lent parce qu'il doit aussi remélanger un deck de 1040 cartes chaque fois qu'il devient vide.

### Page de liens pour la démo

`scripts/demo_liens.html` est une page qu'on ouvre directement dans le navigateur, en double-cliquant dessus. Elle contient tous les liens de la démo dans l'ordre : création des decks, piges, piles, retours, mélanges, images et erreurs. Le résultat attendu est écrit sous chaque lien. On colle le `deck_id` reçu à l'étape 2, et tous les liens suivants se remplissent tout seuls. Il faut suivre les étapes dans l'ordre, sinon les résultats attendus ne correspondent plus. Si le serveur ne roule pas sur `http://localhost:8080`, on peut changer l'adresse en haut de la page.

J'ai demandé à Claude de me faire cette page HTML pour faciliter la présentation vidéo, et aussi pour refaire les tests facilement au besoin.

### Script de démonstration de la concurrence

```bash
./scripts/demo_concurrence.sh                 # le serveur doit déjà rouler sur http://localhost:8080
```

Le script envoie 60 piges en même temps avec `curl` sur un deck pas mélangé. Il vérifie qu'on reçoit les 52 cartes, chacune une seule fois, et que les 8 autres requêtes sont refusées. Ensuite, il fait 150 piges sur un deck de 6 paquets et vérifie qu'il y a encore 312 cartes au total.

## Problèmes rencontrés

- **Le pilote SQLite ne compilait pas.** Avec TDM-GCC 10.3 sous Windows, `go-sqlite3` donnait l'erreur `'GetTickCount64' undeclared`. Pour régler ça, il faut dire au compilateur de cibler au moins Windows 7 en ajoutant `-D_WIN32_WINNT=0x0601` dans `CGO_CFLAGS`. Je l'ai mis avec `go env -w` pour ne pas avoir à le refaire à chaque fois.
- **La base `:memory:` dans les tests.** Au début, je voulais utiliser une base en mémoire dans les tests. Le problème, c'est que `database/sql` ouvre plusieurs connexions, et avec `:memory:` chaque connexion a sa propre base vide. Les tables créées sur une connexion n'existaient donc pas pour les autres workers. Maintenant, les tests créent un vrai fichier dans `t.TempDir()`.
- **Le premier build avec `-race`.** La première fois, `go test -race` n'affichait rien pendant plus d'une minute et je pensais que ça bloquait. En fait, Go recompilait SQLite en entier. Les fois suivantes, c'est rapide parce que c'est en cache.

## Utilisation de l'intelligence artificielle

J'ai utilisé Claude pendant le projet pour m'aider à corriger des bugs et pour faire une interface web qui facilite les tests (la page `scripts/demo_liens.html` décrite plus haut).

## Organisation du code

```
main.go          configuration, démarrage et arrêt propre
database/        InitDB, schéma, worker pool, cache des decks, requêtes SQL, historique
handlers/        routes, handlers, middlewares, réponses JSON et erreurs, images
models/          cartes, réponses JSON, erreurs sentinelles, noms des opérations
utils/           codes de cartes, ordre d'un deck neuf, identifiants, paramètres
static/img/SVG/  les 52 cartes, les 2 jokers (X1, X2) et le dos (back.svg)
scripts/         script de démonstration de la concurrence et page de liens pour la démo
```

Les choix de conception sont expliqués dans [ARCHITECTURE.md](ARCHITECTURE.md).

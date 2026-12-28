package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/tercia/watcher-backend/migrations"
)

// DBTX permite que los métodos de Store operen tanto sobre *pgxpool.Pool como sobre pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Store struct {
	pool *pgxpool.Pool
	q    DBTX
}

func Connect(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL inválida: %w", err)
	}
	cfg.MaxConns = 15
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("conectando a PostgreSQL: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping a PostgreSQL falló: %w", err)
	}
	return &Store{pool: pool, q: pool}, nil
}

func (s *Store) Close() {
	if s.pool != nil {
		s.pool.Close()
	}
}

func (s *Store) Ping(ctx context.Context) error {
	var ok int
	return s.q.QueryRow(ctx, "SELECT 1").Scan(&ok)
}

// InTx ejecuta fn dentro de una transacción atómica. Si fn retorna error, hace rollback automático.
func (s *Store) InTx(ctx context.Context, fn func(txStore *Store) error) error {
	if tx, alreadyInTx := s.q.(pgx.Tx); alreadyInTx {
		nested, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		defer nested.Rollback(ctx)
		if err := fn(&Store{pool: s.pool, q: nested}); err != nil {
			return err
		}
		return nested.Commit(ctx)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciando transacción: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := fn(&Store{pool: s.pool, q: tx}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RunMigrations aplica las migraciones SQL embebidas usando la conexión DIRECTA (sin -pooler de Neon).
func RunMigrations(ctx context.Context, directDSN string) error {
	if strings.Contains(directDSN, "-pooler.") {
		return fmt.Errorf("DATABASE_URL_DIRECT apunta al pooler de Neon; usa la URL directa sin '-pooler'")
	}

	db, err := sql.Open("pgx", directDSN)
	if err != nil {
		return fmt.Errorf("abriendo conexión directa: %w", err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping en conexión directa: %w", err)
	}

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("configurando dialecto goose: %w", err)
	}
	if err := goose.UpContext(ctx, db, "."); err != nil {
		return fmt.Errorf("ejecutando migraciones: %w", err)
	}
	return nil
}
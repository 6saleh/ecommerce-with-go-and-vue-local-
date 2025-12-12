package store

import (
    "context"
    "errors"
    "fmt"
    "regexp"
    "strings"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
)

// Product represents a product row
type Product struct {
    ID           int64     `json:"id"`
    Title        string    `json:"title"`
    Slug         string    `json:"slug"`
    Description  *string   `json:"description,omitempty"`
    PriceCents   int       `json:"price_cents"`
    Currency     string    `json:"currency"`
    IsActive     bool      `json:"is_active"`
    CreatedAt    time.Time `json:"created_at"`
    UpdatedAt    time.Time `json:"updated_at"`
}

type ProductRepository struct {
    pool *pgxpool.Pool
}

func NewProductRepository(pool *pgxpool.Pool) *ProductRepository {
    return &ProductRepository{pool: pool}
}

func (r *ProductRepository) List(ctx context.Context, limit, offset int) ([]Product, error) {
    if limit <= 0 || limit > 100 {
        limit = 20
    }
    if offset < 0 {
        offset = 0
    }

    rows, err := r.pool.Query(ctx, `
        SELECT id, title, slug, description, price_cents, currency, is_active, created_at, updated_at
        FROM products
        ORDER BY id DESC
        LIMIT $1 OFFSET $2
    `, limit, offset)
    if err != nil {
        return nil, err
    }
    defer rows.Close()

    var items []Product
    for rows.Next() {
        var p Product
        if err := rows.Scan(&p.ID, &p.Title, &p.Slug, &p.Description, &p.PriceCents, &p.Currency, &p.IsActive, &p.CreatedAt, &p.UpdatedAt); err != nil {
            return nil, err
        }
        items = append(items, p)
    }
    return items, rows.Err()
}

func (r *ProductRepository) GetByID(ctx context.Context, id int64) (*Product, error) {
    var p Product
    err := r.pool.QueryRow(ctx, `
        SELECT id, title, slug, description, price_cents, currency, is_active, created_at, updated_at
        FROM products WHERE id=$1
    `, id).Scan(&p.ID, &p.Title, &p.Slug, &p.Description, &p.PriceCents, &p.Currency, &p.IsActive, &p.CreatedAt, &p.UpdatedAt)
    if err != nil {
        if errors.Is(err, pgx.ErrNoRows) {
            return nil, nil
        }
        return nil, err
    }
    return &p, nil
}

func (r *ProductRepository) GetBySlug(ctx context.Context, slug string) (*Product, error) {
    var p Product
    err := r.pool.QueryRow(ctx, `
        SELECT id, title, slug, description, price_cents, currency, is_active, created_at, updated_at
        FROM products WHERE slug=$1
    `, slug).Scan(&p.ID, &p.Title, &p.Slug, &p.Description, &p.PriceCents, &p.Currency, &p.IsActive, &p.CreatedAt, &p.UpdatedAt)
    if err != nil {
        if errors.Is(err, pgx.ErrNoRows) {
            return nil, nil
        }
        return nil, err
    }
    return &p, nil
}

type CreateProductParams struct {
    Title       string  `json:"title"`
    Slug        string  `json:"slug"`
    Description *string `json:"description"`
    PriceCents  int     `json:"price_cents"`
    Currency    string  `json:"currency"`
    IsActive    bool    `json:"is_active"`
}

func (r *ProductRepository) Create(ctx context.Context, in CreateProductParams) (*Product, error) {
    if strings.TrimSpace(in.Title) == "" {
        return nil, fmt.Errorf("title is required")
    }
    if in.PriceCents < 0 {
        return nil, fmt.Errorf("price_cents must be >= 0")
    }
    if in.Currency == "" {
        in.Currency = "USD"
    }
    slug := in.Slug
    if slug == "" {
        slug = slugify(in.Title)
    } else {
        slug = slugify(slug)
    }
    unique, err := r.ensureUniqueSlug(ctx, slug)
    if err != nil {
        return nil, err
    }
    slug = unique

    var p Product
    err = r.pool.QueryRow(ctx, `
        INSERT INTO products (title, slug, description, price_cents, currency, is_active)
        VALUES ($1,$2,$3,$4,$5,$6)
        RETURNING id, title, slug, description, price_cents, currency, is_active, created_at, updated_at
    `, in.Title, slug, in.Description, in.PriceCents, in.Currency, in.IsActive).Scan(
        &p.ID, &p.Title, &p.Slug, &p.Description, &p.PriceCents, &p.Currency, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
    )
    if err != nil {
        return nil, err
    }
    return &p, nil
}

type UpdateProductParams struct {
    Title       string  `json:"title"`
    Slug        string  `json:"slug"`
    Description *string `json:"description"`
    PriceCents  int     `json:"price_cents"`
    Currency    string  `json:"currency"`
    IsActive    bool    `json:"is_active"`
}

func (r *ProductRepository) Update(ctx context.Context, id int64, in UpdateProductParams) (*Product, error) {
    if strings.TrimSpace(in.Title) == "" {
        return nil, fmt.Errorf("title is required")
    }
    if in.PriceCents < 0 {
        return nil, fmt.Errorf("price_cents must be >= 0")
    }
    if in.Currency == "" {
        in.Currency = "USD"
    }
    slug := slugify(in.Slug)
    if slug == "" {
        // keep existing slug
        var current string
        if err := r.pool.QueryRow(ctx, `SELECT slug FROM products WHERE id=$1`, id).Scan(&current); err == nil {
            slug = current
        } else {
            slug = slugify(in.Title)
        }
    }
    unique, err := r.ensureUniqueSlugForUpdate(ctx, id, slug)
    if err != nil {
        return nil, err
    }
    slug = unique

    var p Product
    err = r.pool.QueryRow(ctx, `
        UPDATE products
        SET title=$1, slug=$2, description=$3, price_cents=$4, currency=$5, is_active=$6, updated_at=NOW()
        WHERE id=$7
        RETURNING id, title, slug, description, price_cents, currency, is_active, created_at, updated_at
    `, in.Title, slug, in.Description, in.PriceCents, in.Currency, in.IsActive, id).Scan(
        &p.ID, &p.Title, &p.Slug, &p.Description, &p.PriceCents, &p.Currency, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
    )
    if err != nil {
        if errors.Is(err, pgx.ErrNoRows) {
            return nil, nil
        }
        return nil, err
    }
    return &p, nil
}

func (r *ProductRepository) Delete(ctx context.Context, id int64) (bool, error) {
    ct, err := r.pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, id)
    if err != nil {
        return false, err
    }
    return ct.RowsAffected() > 0, nil
}

func (r *ProductRepository) ensureUniqueSlug(ctx context.Context, base string) (string, error) {
    slug := base
    i := 0
    for {
        var exists bool
        err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE slug=$1)`, slug).Scan(&exists)
        if err != nil {
            return "", err
        }
        if !exists {
            return slug, nil
        }
        i++
        slug = fmt.Sprintf("%s-%d", base, i)
    }
}

func (r *ProductRepository) ensureUniqueSlugForUpdate(ctx context.Context, id int64, base string) (string, error) {
    slug := base
    i := 0
    for {
        var otherID int64
        err := r.pool.QueryRow(ctx, `SELECT id FROM products WHERE slug=$1`, slug).Scan(&otherID)
        if errors.Is(err, pgx.ErrNoRows) {
            return slug, nil
        }
        if err != nil {
            return "", err
        }
        if otherID == id {
            return slug, nil
        }
        i++
        slug = fmt.Sprintf("%s-%d", base, i)
    }
}

var nonSlug = regexp.MustCompile(`[^a-z0-9\-]+`)

func slugify(s string) string {
    s = strings.ToLower(strings.TrimSpace(s))
    s = strings.ReplaceAll(s, " ", "-")
    s = strings.ReplaceAll(s, "_", "-")
    s = nonSlug.ReplaceAllString(s, "")
    s = strings.Trim(s, "-")
    if s == "" {
        s = fmt.Sprintf("prod-%d", time.Now().Unix())
    }
    return s
}

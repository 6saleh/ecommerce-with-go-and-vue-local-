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

type Category struct {
    ID        int64     `json:"id"`
    Name      string    `json:"name"`
    Slug      string    `json:"slug"`
    ParentID  *int64    `json:"parent_id"`
    CreatedAt time.Time `json:"created_at"`
    UpdatedAt time.Time `json:"updated_at"`
}

type CategoryRepository struct {
    pool *pgxpool.Pool
}

func NewCategoryRepository(pool *pgxpool.Pool) *CategoryRepository { return &CategoryRepository{pool: pool} }

func (r *CategoryRepository) List(ctx context.Context, parentID *int64, limit, offset int) ([]Category, error) {
    if limit <= 0 || limit > 100 { limit = 50 }
    if offset < 0 { offset = 0 }

    var rows pgx.Rows
    var err error
    if parentID != nil {
        rows, err = r.pool.Query(ctx, `
            SELECT id, name, slug, parent_id, created_at, updated_at
            FROM categories WHERE parent_id=$1
            ORDER BY id DESC LIMIT $2 OFFSET $3
        `, *parentID, limit, offset)
    } else {
        rows, err = r.pool.Query(ctx, `
            SELECT id, name, slug, parent_id, created_at, updated_at
            FROM categories
            ORDER BY id DESC LIMIT $1 OFFSET $2
        `, limit, offset)
    }
    if err != nil { return nil, err }
    defer rows.Close()

    var items []Category
    for rows.Next() {
        var c Category
        if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.ParentID, &c.CreatedAt, &c.UpdatedAt); err != nil { return nil, err }
        items = append(items, c)
    }
    return items, rows.Err()
}

func (r *CategoryRepository) GetByID(ctx context.Context, id int64) (*Category, error) {
    var c Category
    err := r.pool.QueryRow(ctx, `
        SELECT id, name, slug, parent_id, created_at, updated_at FROM categories WHERE id=$1
    `, id).Scan(&c.ID, &c.Name, &c.Slug, &c.ParentID, &c.CreatedAt, &c.UpdatedAt)
    if err != nil {
        if errors.Is(err, pgx.ErrNoRows) { return nil, nil }
        return nil, err
    }
    return &c, nil
}

func (r *CategoryRepository) GetBySlug(ctx context.Context, slug string) (*Category, error) {
    var c Category
    err := r.pool.QueryRow(ctx, `
        SELECT id, name, slug, parent_id, created_at, updated_at FROM categories WHERE slug=$1
    `, slug).Scan(&c.ID, &c.Name, &c.Slug, &c.ParentID, &c.CreatedAt, &c.UpdatedAt)
    if err != nil {
        if errors.Is(err, pgx.ErrNoRows) { return nil, nil }
        return nil, err
    }
    return &c, nil
}

type CreateCategoryParams struct {
    Name     string  `json:"name"`
    Slug     string  `json:"slug"`
    ParentID *int64  `json:"parent_id"`
}

func (r *CategoryRepository) Create(ctx context.Context, in CreateCategoryParams) (*Category, error) {
    if strings.TrimSpace(in.Name) == "" { return nil, fmt.Errorf("name is required") }
    slug := in.Slug
    if slug == "" { slug = slugify(in.Name) } else { slug = slugify(slug) }
    unique, err := r.ensureUniqueSlug(ctx, slug)
    if err != nil { return nil, err }
    slug = unique

    var c Category
    err = r.pool.QueryRow(ctx, `
        INSERT INTO categories (name, slug, parent_id)
        VALUES ($1,$2,$3)
        RETURNING id, name, slug, parent_id, created_at, updated_at
    `, in.Name, slug, in.ParentID).Scan(&c.ID, &c.Name, &c.Slug, &c.ParentID, &c.CreatedAt, &c.UpdatedAt)
    if err != nil { return nil, err }
    return &c, nil
}

type UpdateCategoryParams struct {
    Name     string  `json:"name"`
    Slug     string  `json:"slug"`
    ParentID *int64  `json:"parent_id"`
}

func (r *CategoryRepository) Update(ctx context.Context, id int64, in UpdateCategoryParams) (*Category, error) {
    if strings.TrimSpace(in.Name) == "" { return nil, fmt.Errorf("name is required") }
    slug := slugify(in.Slug)
    if slug == "" {
        var current string
        if err := r.pool.QueryRow(ctx, `SELECT slug FROM categories WHERE id=$1`, id).Scan(&current); err == nil { slug = current } else { slug = slugify(in.Name) }
    }
    unique, err := r.ensureUniqueSlugForUpdate(ctx, id, slug)
    if err != nil { return nil, err }
    slug = unique

    var c Category
    err = r.pool.QueryRow(ctx, `
        UPDATE categories
        SET name=$1, slug=$2, parent_id=$3, updated_at=NOW()
        WHERE id=$4
        RETURNING id, name, slug, parent_id, created_at, updated_at
    `, in.Name, slug, in.ParentID, id).Scan(&c.ID, &c.Name, &c.Slug, &c.ParentID, &c.CreatedAt, &c.UpdatedAt)
    if err != nil {
        if errors.Is(err, pgx.ErrNoRows) { return nil, nil }
        return nil, err
    }
    return &c, nil
}

func (r *CategoryRepository) Delete(ctx context.Context, id int64) (bool, error) {
    ct, err := r.pool.Exec(ctx, `DELETE FROM categories WHERE id=$1`, id)
    if err != nil { return false, err }
    return ct.RowsAffected() > 0, nil
}

func (r *CategoryRepository) ensureUniqueSlug(ctx context.Context, base string) (string, error) {
    slug := base
    i := 0
    for {
        var exists bool
        if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM categories WHERE slug=$1)`, slug).Scan(&exists); err != nil { return "", err }
        if !exists { return slug, nil }
        i++
        slug = fmt.Sprintf("%s-%d", base, i)
    }
}

func (r *CategoryRepository) ensureUniqueSlugForUpdate(ctx context.Context, id int64, base string) (string, error) {
    slug := base
    i := 0
    for {
        var otherID int64
        err := r.pool.QueryRow(ctx, `SELECT id FROM categories WHERE slug=$1`, slug).Scan(&otherID)
        if errors.Is(err, pgx.ErrNoRows) { return slug, nil }
        if err != nil { return "", err }
        if otherID == id { return slug, nil }
        i++
        slug = fmt.Sprintf("%s-%d", base, i)
    }
}

var nonSlugCat = regexp.MustCompile(`[^a-z0-9\-]+`)

func slugifyCategory(s string) string {
    s = strings.ToLower(strings.TrimSpace(s))
    s = strings.ReplaceAll(s, " ", "-")
    s = strings.ReplaceAll(s, "_", "-")
    s = nonSlugCat.ReplaceAllString(s, "")
    s = strings.Trim(s, "-")
    if s == "" { s = fmt.Sprintf("cat-%d", time.Now().Unix()) }
    return s
}

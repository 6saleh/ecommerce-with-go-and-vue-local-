package store

import (
    "context"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
)

// ProductImage represents a product image row
type ProductImage struct {
    ID         int64     `json:"id"`
    ProductID  int64     `json:"product_id"`
    ObjectKey  string    `json:"object_key"`
    IsPrimary  bool      `json:"is_primary"`
    Position   int       `json:"position"`
    CreatedAt  time.Time `json:"created_at"`
}

type ProductImageRepository struct {
    pool *pgxpool.Pool
}

func NewProductImageRepository(pool *pgxpool.Pool) *ProductImageRepository {
    return &ProductImageRepository{pool: pool}
}

func (r *ProductImageRepository) ListByProduct(ctx context.Context, productID int64) ([]ProductImage, error) {
    rows, err := r.pool.Query(ctx, `
        SELECT id, product_id, object_key, is_primary, position, created_at
        FROM product_images WHERE product_id=$1 ORDER BY position ASC, id ASC
    `, productID)
    if err != nil {
        return nil, err
    }
    defer rows.Close()
    var items []ProductImage
    for rows.Next() {
        var img ProductImage
        if err := rows.Scan(&img.ID, &img.ProductID, &img.ObjectKey, &img.IsPrimary, &img.Position, &img.CreatedAt); err != nil {
            return nil, err
        }
        items = append(items, img)
    }
    return items, rows.Err()
}

func (r *ProductImageRepository) Get(ctx context.Context, productID, imageID int64) (*ProductImage, error) {
    var img ProductImage
    err := r.pool.QueryRow(ctx, `
        SELECT id, product_id, object_key, is_primary, position, created_at
        FROM product_images WHERE product_id=$1 AND id=$2
    `, productID, imageID).Scan(&img.ID, &img.ProductID, &img.ObjectKey, &img.IsPrimary, &img.Position, &img.CreatedAt)
    if err != nil {
        if err == pgx.ErrNoRows {
            return nil, nil
        }
        return nil, err
    }
    return &img, nil
}

func (r *ProductImageRepository) Create(ctx context.Context, productID int64, objectKey string, makePrimary bool) (*ProductImage, error) {
    tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
    if err != nil {
        return nil, err
    }
    defer func() { _ = tx.Rollback(ctx) }()

    var pos int
    err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(position)+1, 0) FROM product_images WHERE product_id=$1`, productID).Scan(&pos)
    if err != nil {
        return nil, err
    }

    var img ProductImage
    err = tx.QueryRow(ctx, `
        INSERT INTO product_images (product_id, object_key, is_primary, position)
        VALUES ($1,$2,false,$3)
        RETURNING id, product_id, object_key, is_primary, position, created_at
    `, productID, objectKey, pos).Scan(&img.ID, &img.ProductID, &img.ObjectKey, &img.IsPrimary, &img.Position, &img.CreatedAt)
    if err != nil {
        return nil, err
    }

    if makePrimary {
        if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=false WHERE product_id=$1`, productID); err != nil {
            return nil, err
        }
        if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=true WHERE id=$1`, img.ID); err != nil {
            return nil, err
        }
        img.IsPrimary = true
    }

    if err := tx.Commit(ctx); err != nil {
        return nil, err
    }
    return &img, nil
}

func (r *ProductImageRepository) SetPrimary(ctx context.Context, productID, imageID int64) (bool, error) {
    tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
    if err != nil {
        return false, err
    }
    defer func() { _ = tx.Rollback(ctx) }()

    // ensure image exists
    var exists bool
    if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_images WHERE id=$1 AND product_id=$2)`, imageID, productID).Scan(&exists); err != nil {
        return false, err
    }
    if !exists {
        return false, nil
    }

    if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=false WHERE product_id=$1`, productID); err != nil {
        return false, err
    }
    if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=true WHERE id=$1`, imageID); err != nil {
        return false, err
    }

    if err := tx.Commit(ctx); err != nil {
        return false, err
    }
    return true, nil
}

// Delete returns the object key to allow caller to delete from S3
func (r *ProductImageRepository) Delete(ctx context.Context, productID, imageID int64) (string, bool, error) {
    tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
    if err != nil {
        return "", false, err
    }
    defer func() { _ = tx.Rollback(ctx) }()

    var objectKey string
    err = tx.QueryRow(ctx, `DELETE FROM product_images WHERE id=$1 AND product_id=$2 RETURNING object_key`, imageID, productID).Scan(&objectKey)
    if err != nil {
        if err == pgx.ErrNoRows {
            return "", false, nil
        }
        return "", false, err
    }

    if err := tx.Commit(ctx); err != nil {
        return "", false, err
    }
    return objectKey, true, nil
}

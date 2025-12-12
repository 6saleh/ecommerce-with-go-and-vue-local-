package httpserver

import (
    "context"
    "encoding/json"
    "fmt"
    "io"
    "time"
    "net/http"
    "path/filepath"
    "strings"

    "ecommerce/internal/config"

    "github.com/go-chi/chi/v5"
    chiMiddleware "github.com/go-chi/chi/v5/middleware"
    "github.com/go-chi/cors"
    "github.com/jackc/pgx/v5/pgxpool"
    minio "github.com/minio/minio-go/v7"
    "github.com/minio/minio-go/v7/pkg/credentials"
    "ecommerce/internal/store"
    "github.com/golang-jwt/jwt/v5"
    "golang.org/x/crypto/bcrypt"
)

func BuildRouter(cfg *config.Config, db *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()

	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.RealIP)
	r.Use(chiMiddleware.Recoverer)
	r.Use(chiMiddleware.Logger)

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.CORSAllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

    r.Route("/api", func(api chi.Router) {
        // Auth endpoints
        api.Post("/auth/login", func(w http.ResponseWriter, r *http.Request) {
            type loginReq struct{ Email string `json:"email"`; Password string `json:"password"` }
            var req loginReq
            if err := json.NewDecoder(r.Body).Decode(&req); err != nil { http.Error(w, "invalid json", http.StatusBadRequest); return }
            // fetch user and verify
            var id int64
            var passwordHash string
            err := db.QueryRow(r.Context(), `SELECT id, password_hash FROM users WHERE email=$1 AND is_active=true`, strings.ToLower(strings.TrimSpace(req.Email))).Scan(&id, &passwordHash)
            if err != nil { http.Error(w, "invalid credentials", http.StatusUnauthorized); return }
            if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)) != nil { http.Error(w, "invalid credentials", http.StatusUnauthorized); return }

            claims := jwt.MapClaims{
                "sub": id,
                "email": strings.ToLower(strings.TrimSpace(req.Email)),
                "exp": time.Now().Add(time.Duration(cfg.JWTTTLMinutes) * time.Minute).Unix(),
                "iat": time.Now().Unix(),
            }
            token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
            s, err := token.SignedString([]byte(cfg.JWTSecret))
            if err != nil { http.Error(w, "token error", http.StatusInternalServerError); return }
            writeJSON(w, http.StatusOK, map[string]string{"token": s})
        })
        api.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
            type health struct {
                Status string `json:"status"`
                DB     string `json:"db"`
            }
            h := health{Status: "ok", DB: "unknown"}

            if db != nil {
                if err := db.Ping(r.Context()); err != nil {
                    h.DB = "down"
                    w.Header().Set("Content-Type", "application/json")
                    w.WriteHeader(http.StatusServiceUnavailable)
                    _ = json.NewEncoder(w).Encode(h)
                    return
                }
                h.DB = "up"
            }

            w.Header().Set("Content-Type", "application/json")
            w.WriteHeader(http.StatusOK)
            _ = json.NewEncoder(w).Encode(h)
        })

        // Simple file upload to MinIO (returns URL and object key)
        api.Post("/uploads", func(w http.ResponseWriter, r *http.Request) {
            if cfg.S3Bucket == "" || cfg.S3Endpoint == "" || cfg.S3AccessKey == "" || cfg.S3SecretKey == "" {
                http.Error(w, "storage not configured", http.StatusFailedDependency)
                return
            }

            err := r.ParseMultipartForm(25 << 20) // 25MB
            if err != nil {
                http.Error(w, fmt.Sprintf("invalid form: %v", err), http.StatusBadRequest)
                return
            }

            file, header, err := r.FormFile("file")
            if err != nil {
                http.Error(w, "file is required", http.StatusBadRequest)
                return
            }
            defer file.Close()

            // sanitize filename
            base := filepath.Base(header.Filename)
            base = strings.ReplaceAll(base, " ", "-")
            if base == "" || base == "." || base == ".." {
                base = fmt.Sprintf("upload-%d.bin", time.Now().Unix())
            }
            objectName := fmt.Sprintf("uploads/%d-%s", time.Now().UnixNano(), base)

            // Use MinIO S3 API via presigned PUT to avoid adding SDK for now
            // Fallback to simple proxy upload using minio S3 API with V4 signing
            // Implement lightweight uploader using minio-go SDK

            url, err := uploadToS3(r.Context(), cfg, objectName, file, header.Size, header.Header.Get("Content-Type"))
            if err != nil {
                http.Error(w, fmt.Sprintf("upload failed: %v", err), http.StatusInternalServerError)
                return
            }

            w.Header().Set("Content-Type", "application/json")
            w.WriteHeader(http.StatusCreated)
            _ = json.NewEncoder(w).Encode(map[string]string{
                "object": objectName,
                "url":    url,
            })
        })

        // Products CRUD
        api.Route("/products", func(prod chi.Router) {
            repo := store.NewProductRepository(db)
            imgRepo := store.NewProductImageRepository(db)

            prod.Get("/", func(w http.ResponseWriter, r *http.Request) {
                qv := r.URL.Query()
                limit := atoiDefault(qv.Get("limit"), 20)
                offset := atoiDefault(qv.Get("offset"), 0)
                q := strings.TrimSpace(qv.Get("q"))
                categoryIDStr := qv.Get("category")
                var categoryID int64
                if categoryIDStr != "" {
                    var ok bool
                    categoryID, ok = parseIDParam(categoryIDStr)
                    if !ok { http.Error(w, "invalid category", http.StatusBadRequest); return }
                }
                var isActivePtr *bool
                if v := strings.ToLower(qv.Get("is_active")); v == "true" || v == "false" {
                    b := v == "true"
                    isActivePtr = &b
                }
                sort := qv.Get("sort") // created_at_desc (def), created_at_asc, price_asc, price_desc

                items, err := listProductsFiltered(r.Context(), db, q, categoryIDStr != "", categoryID, isActivePtr, sort, limit, offset)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                writeJSON(w, http.StatusOK, items)
            })

            prod.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok {
                    http.Error(w, "invalid id", http.StatusBadRequest)
                    return
                }
                item, err := repo.GetByID(r.Context(), id)
                if err != nil {
                    http.Error(w, err.Error(), http.StatusInternalServerError)
                    return
                }
                if item == nil {
                    http.NotFound(w, r)
                    return
                }
                writeJSON(w, http.StatusOK, item)
            })

            type createReq struct {
                Title       string  `json:"title"`
                Slug        string  `json:"slug"`
                Description *string `json:"description"`
                PriceCents  int     `json:"price_cents"`
                Currency    string  `json:"currency"`
                IsActive    bool    `json:"is_active"`
            }

            prod.With(authMiddleware(cfg)).Post("/", func(w http.ResponseWriter, r *http.Request) {
                var req createReq
                if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                    http.Error(w, "invalid json", http.StatusBadRequest)
                    return
                }
                p, err := repo.Create(r.Context(), store.CreateProductParams{
                    Title:       req.Title,
                    Slug:        req.Slug,
                    Description: req.Description,
                    PriceCents:  req.PriceCents,
                    Currency:    req.Currency,
                    IsActive:    req.IsActive,
                })
                if err != nil {
                    http.Error(w, err.Error(), http.StatusBadRequest)
                    return
                }
                writeJSON(w, http.StatusCreated, p)
            })

            prod.With(authMiddleware(cfg)).Put("/{id}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok {
                    http.Error(w, "invalid id", http.StatusBadRequest)
                    return
                }
                var req createReq
                if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
                    http.Error(w, "invalid json", http.StatusBadRequest)
                    return
                }
                p, err := repo.Update(r.Context(), id, store.UpdateProductParams{
                    Title:       req.Title,
                    Slug:        req.Slug,
                    Description: req.Description,
                    PriceCents:  req.PriceCents,
                    Currency:    req.Currency,
                    IsActive:    req.IsActive,
                })
                if err != nil {
                    http.Error(w, err.Error(), http.StatusBadRequest)
                    return
                }
                if p == nil {
                    http.NotFound(w, r)
                    return
                }
                writeJSON(w, http.StatusOK, p)
            })

            prod.With(authMiddleware(cfg)).Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok {
                    http.Error(w, "invalid id", http.StatusBadRequest)
                    return
                }
                okDeleted, err := repo.Delete(r.Context(), id)
                if err != nil {
                    http.Error(w, err.Error(), http.StatusInternalServerError)
                    return
                }
                if !okDeleted {
                    http.NotFound(w, r)
                    return
                }
                w.WriteHeader(http.StatusNoContent)
            })

            // Product images endpoints
            prod.Get("/{id}/images", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok {
                    http.Error(w, "invalid id", http.StatusBadRequest)
                    return
                }
                items, err := imgRepo.ListByProduct(r.Context(), id)
                if err != nil {
                    http.Error(w, err.Error(), http.StatusInternalServerError)
                    return
                }
                writeJSON(w, http.StatusOK, items)
            })

            // Attach uploaded object to product
            type addImgReq struct {
                ObjectKey  string `json:"object_key"`
                MakePrimary bool  `json:"make_primary"`
            }
            prod.With(authMiddleware(cfg)).Post("/{id}/images", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok {
                    http.Error(w, "invalid id", http.StatusBadRequest)
                    return
                }
                var req addImgReq
                if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ObjectKey) == "" {
                    http.Error(w, "invalid json or object_key", http.StatusBadRequest)
                    return
                }
                img, err := imgRepo.Create(r.Context(), id, req.ObjectKey, req.MakePrimary)
                if err != nil {
                    http.Error(w, err.Error(), http.StatusBadRequest)
                    return
                }
                // return public URL to image as well
                publicURL := buildPublicURL(cfg, req.ObjectKey)
                writeJSON(w, http.StatusCreated, map[string]any{
                    "image": img,
                    "url":   publicURL,
                })
            })

            // Set primary image
            prod.With(authMiddleware(cfg)).Post("/{id}/images/{imageId}/primary", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                imageID, ok := parseIDParam(chi.URLParam(r, "imageId"))
                if !ok { http.Error(w, "invalid image id", http.StatusBadRequest); return }
                updated, err := imgRepo.SetPrimary(r.Context(), id, imageID)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                if !updated { http.NotFound(w, r); return }
                w.WriteHeader(http.StatusNoContent)
            })

            // Delete image: also remove from MinIO
            prod.With(authMiddleware(cfg)).Delete("/{id}/images/{imageId}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                imageID, ok := parseIDParam(chi.URLParam(r, "imageId"))
                if !ok { http.Error(w, "invalid image id", http.StatusBadRequest); return }
                objectKey, okDel, err := imgRepo.Delete(r.Context(), id, imageID)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                if !okDel { http.NotFound(w, r); return }
                // try delete from S3, ignore error to avoid blocking DB deletion
                _ = deleteFromS3(r.Context(), cfg, objectKey)
                w.WriteHeader(http.StatusNoContent)
            })

            // Product-Category linking
            prod.Get("/{id}/categories", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                rows, err := db.Query(r.Context(), `
                    SELECT c.id, c.name, c.slug, c.parent_id, c.created_at, c.updated_at
                    FROM product_categories pc JOIN categories c ON c.id = pc.category_id
                    WHERE pc.product_id=$1 ORDER BY c.name ASC
                `, id)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                defer rows.Close()
                var items []store.Category
                for rows.Next() {
                    var c store.Category
                    if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.ParentID, &c.CreatedAt, &c.UpdatedAt); err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                    items = append(items, c)
                }
                writeJSON(w, http.StatusOK, items)
            })

            type linkReq struct { CategoryID int64 `json:"category_id"` }
            prod.With(authMiddleware(cfg)).Post("/{id}/categories", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                var req linkReq
                if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CategoryID <= 0 { http.Error(w, "invalid json", http.StatusBadRequest); return }
                _, err := db.Exec(r.Context(), `
                    INSERT INTO product_categories(product_id, category_id)
                    VALUES ($1,$2) ON CONFLICT DO NOTHING
                `, id, req.CategoryID)
                if err != nil { http.Error(w, err.Error(), http.StatusBadRequest); return }
                w.WriteHeader(http.StatusCreated)
            })

            prod.With(authMiddleware(cfg)).Delete("/{id}/categories/{categoryId}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                catID, ok := parseIDParam(chi.URLParam(r, "categoryId"))
                if !ok { http.Error(w, "invalid category id", http.StatusBadRequest); return }
                ct, err := db.Exec(r.Context(), `DELETE FROM product_categories WHERE product_id=$1 AND category_id=$2`, id, catID)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                if ct.RowsAffected() == 0 { http.NotFound(w, r); return }
                w.WriteHeader(http.StatusNoContent)
            })
        })

        // Categories CRUD
        api.Route("/categories", func(cat chi.Router) {
            crepo := store.NewCategoryRepository(db)

            cat.Get("/", func(w http.ResponseWriter, r *http.Request) {
                q := r.URL.Query()
                limit := atoiDefault(q.Get("limit"), 50)
                offset := atoiDefault(q.Get("offset"), 0)
                var parentID *int64
                if s := q.Get("parent_id"); s != "" {
                    if id, ok := parseIDParam(s); ok { parentID = &id } else { http.Error(w, "invalid parent_id", http.StatusBadRequest); return }
                }
                items, err := crepo.List(r.Context(), parentID, limit, offset)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                writeJSON(w, http.StatusOK, items)
            })

            cat.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                item, err := crepo.GetByID(r.Context(), id)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                if item == nil { http.NotFound(w, r); return }
                writeJSON(w, http.StatusOK, item)
            })

            type catReq struct {
                Name     string  `json:"name"`
                Slug     string  `json:"slug"`
                ParentID *int64  `json:"parent_id"`
            }

            cat.With(authMiddleware(cfg)).Post("/", func(w http.ResponseWriter, r *http.Request) {
                var req catReq
                if err := json.NewDecoder(r.Body).Decode(&req); err != nil { http.Error(w, "invalid json", http.StatusBadRequest); return }
                item, err := crepo.Create(r.Context(), store.CreateCategoryParams{Name: req.Name, Slug: req.Slug, ParentID: req.ParentID})
                if err != nil { http.Error(w, err.Error(), http.StatusBadRequest); return }
                writeJSON(w, http.StatusCreated, item)
            })

            cat.With(authMiddleware(cfg)).Put("/{id}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                var req catReq
                if err := json.NewDecoder(r.Body).Decode(&req); err != nil { http.Error(w, "invalid json", http.StatusBadRequest); return }
                item, err := crepo.Update(r.Context(), id, store.UpdateCategoryParams{Name: req.Name, Slug: req.Slug, ParentID: req.ParentID})
                if err != nil { http.Error(w, err.Error(), http.StatusBadRequest); return }
                if item == nil { http.NotFound(w, r); return }
                writeJSON(w, http.StatusOK, item)
            })

            cat.With(authMiddleware(cfg)).Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
                id, ok := parseIDParam(chi.URLParam(r, "id"))
                if !ok { http.Error(w, "invalid id", http.StatusBadRequest); return }
                okDel, err := crepo.Delete(r.Context(), id)
                if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
                if !okDel { http.NotFound(w, r); return }
                w.WriteHeader(http.StatusNoContent)
            })
        })

        // End categories & product links
    })

	return r
}

func writeJSON(w http.ResponseWriter, status int, data any) {
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(status)
    _ = json.NewEncoder(w).Encode(data)
}

func atoiDefault(s string, def int) int {
    if s == "" {
        return def
    }
    var v int
    if _, err := fmt.Sscanf(s, "%d", &v); err != nil {
        return def
    }
    return v
}

func parseIDParam(s string) (int64, bool) {
    var id int64
    if _, err := fmt.Sscanf(s, "%d", &id); err != nil || id <= 0 {
        return 0, false
    }
    return id, true
}

// listProductsFiltered applies optional filters without adding complex ORM
func listProductsFiltered(ctx context.Context, db *pgxpool.Pool, q string, hasCategory bool, categoryID int64, isActive *bool, sort string, limit, offset int) ([]store.Product, error) {
    base := `SELECT p.id, p.title, p.slug, p.description, p.price_cents, p.currency, p.is_active, p.created_at, p.updated_at FROM products p`
    where := []string{"1=1"}
    args := []any{}
    idx := 1
    if q != "" {
        where = append(where, fmt.Sprintf("(p.title ILIKE '%%' || $%d || '%%' OR p.slug ILIKE '%%' || $%d || '%%')", idx, idx))
        args = append(args, q)
        idx++
    }
    if isActive != nil {
        where = append(where, fmt.Sprintf("p.is_active = $%d", idx))
        args = append(args, *isActive)
        idx++
    }
    if hasCategory {
        base += " JOIN product_categories pc ON pc.product_id = p.id"
        where = append(where, fmt.Sprintf("pc.category_id = $%d", idx))
        args = append(args, categoryID)
        idx++
    }

    order := "p.created_at DESC"
    switch sort {
    case "created_at_asc":
        order = "p.created_at ASC"
    case "price_asc":
        order = "p.price_cents ASC"
    case "price_desc":
        order = "p.price_cents DESC"
    }

    sql := fmt.Sprintf("%s WHERE %s ORDER BY %s LIMIT $%d OFFSET $%d", base, strings.Join(where, " AND "), order, idx, idx+1)
    args = append(args, limit, offset)

    rows, err := db.Query(ctx, sql, args...)
    if err != nil { return nil, err }
    defer rows.Close()
    var items []store.Product
    for rows.Next() {
        var p store.Product
        if err := rows.Scan(&p.ID, &p.Title, &p.Slug, &p.Description, &p.PriceCents, &p.Currency, &p.IsActive, &p.CreatedAt, &p.UpdatedAt); err != nil {
            return nil, err
        }
        items = append(items, p)
    }
    return items, rows.Err()
}

// authMiddleware validates Bearer JWT and sets context if needed
func authMiddleware(cfg *config.Config) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            auth := r.Header.Get("Authorization")
            if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
                http.Error(w, "missing bearer token", http.StatusUnauthorized)
                return
            }
            tokenStr := strings.TrimSpace(auth[len("Bearer "):])
            _, err := jwt.Parse(tokenStr, func(token *jwt.Token) (interface{}, error) {
                if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
                    return nil, fmt.Errorf("unexpected signing method")
                }
                return []byte(cfg.JWTSecret), nil
            })
            if err != nil {
                http.Error(w, "invalid token", http.StatusUnauthorized)
                return
            }
            next.ServeHTTP(w, r)
        })
    }
}

// uploadToS3 streams the content into MinIO and returns a public URL
func uploadToS3(ctx context.Context, cfg *config.Config, objectName string, reader io.Reader, size int64, contentType string) (string, error) {
    endpoint := strings.TrimSuffix(cfg.S3Endpoint, "/")
    host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
    if contentType == "" {
        contentType = "application/octet-stream"
    }

    client, err := minio.New(host, &minio.Options{
        Creds:  credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
        Secure: cfg.S3SSL,
        Region: cfg.S3Region,
    })
    if err != nil {
        return "", fmt.Errorf("init s3 client: %w", err)
    }

    opts := minio.PutObjectOptions{ContentType: contentType}
    _, err = client.PutObject(ctx, cfg.S3Bucket, objectName, reader, size, opts)
    if err != nil {
        return "", fmt.Errorf("put object: %w", err)
    }

    publicBase := strings.TrimSuffix(cfg.S3PublicBaseURL, "/")
    if publicBase == "" {
        scheme := "http"
        if cfg.S3SSL {
            scheme = "https"
        }
        publicBase = fmt.Sprintf("%s://%s", scheme, host)
    }
    url := fmt.Sprintf("%s/%s/%s", publicBase, cfg.S3Bucket, objectName)
    return url, nil
}

func deleteFromS3(ctx context.Context, cfg *config.Config, objectKey string) error {
    endpoint := strings.TrimSuffix(cfg.S3Endpoint, "/")
    host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
    client, err := minio.New(host, &minio.Options{
        Creds:  credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
        Secure: cfg.S3SSL,
        Region: cfg.S3Region,
    })
    if err != nil {
        return err
    }
    return client.RemoveObject(ctx, cfg.S3Bucket, objectKey, minio.RemoveObjectOptions{})
}

func buildPublicURL(cfg *config.Config, objectKey string) string {
    publicBase := strings.TrimSuffix(cfg.S3PublicBaseURL, "/")
    if publicBase == "" {
        endpoint := strings.TrimSuffix(cfg.S3Endpoint, "/")
        host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
        scheme := "http"
        if cfg.S3SSL { scheme = "https" }
        publicBase = fmt.Sprintf("%s://%s", scheme, host)
    }
    return fmt.Sprintf("%s/%s/%s", publicBase, cfg.S3Bucket, strings.TrimPrefix(objectKey, "/"))
}

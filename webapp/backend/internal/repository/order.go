package repository

import (
	"backend/internal/model"
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

type OrderRepository struct {
	db    DBTX
	cache sync.Map // key:string -> *orderCacheEntry
}

type orderCacheEntry struct {
	orders []model.Order
	total  int
	expiry time.Time
}

func NewOrderRepository(db DBTX) *OrderRepository {
	return &OrderRepository{db: db}
}

// 注文を作成し、生成された注文IDを返す
func (r *OrderRepository) Create(ctx context.Context, order *model.Order) (string, error) {
	query := `INSERT INTO orders (user_id, product_id, shipped_status, created_at) VALUES (?, ?, 'shipping', NOW())`
	result, err := r.db.ExecContext(ctx, query, order.UserID, order.ProductID)
	if err != nil {
		return "", err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d", id), nil
}

// 複数の注文IDのステータスを一括で更新
// 主に配送ロボットが注文を引き受けた際に一括更新をするために使用
func (r *OrderRepository) UpdateStatuses(ctx context.Context, orderIDs []int64, newStatus string) error {
	if len(orderIDs) == 0 {
		return nil
	}
	query, args, err := sqlx.In("UPDATE orders SET shipped_status = ? WHERE order_id IN (?)", newStatus, orderIDs)
	if err != nil {
		return err
	}
	query = r.db.Rebind(query)
	_, err = r.db.ExecContext(ctx, query, args...)
	return err
}

// 配送中(shipped_status:shipping)の注文一覧を取得
func (r *OrderRepository) GetShippingOrders(ctx context.Context) ([]model.Order, error) {
	var orders []model.Order
	query := `
        SELECT
            o.order_id,
            p.weight,
            p.value
        FROM orders o
        JOIN products p ON o.product_id = p.product_id
        WHERE o.shipped_status = 'shipping'
    `
	err := r.db.SelectContext(ctx, &orders, query)
	return orders, err
}

// 注文履歴一覧を取得
func (r *OrderRepository) ListOrders(ctx context.Context, userID int, req model.ListRequest) ([]model.Order, int, error) {
	// キャッシュキー生成（userID を含める）
	const cacheTTL = 10 * time.Second
	cacheKey := strings.Join([]string{
		strconv.Itoa(userID),
		req.Search,
		req.Type,
		req.SortField,
		strings.ToUpper(req.SortOrder),
		strconv.Itoa(req.PageSize),
		strconv.Itoa(req.Offset),
	}, "|")

	// キャッシュチェック
	if v, ok := r.cache.Load(cacheKey); ok {
		ce := v.(*orderCacheEntry)
		if time.Now().Before(ce.expiry) {
			return ce.orders, ce.total, nil
		}
	}

	// 検索無しケースはDB側でソート+ページングを実施しメモリ整列を省略（出力順序は既存安定ソートと同等になるようtieにorder_idを明示）
	if req.Search == "" {
		var orderBy string
		sortOrder := strings.ToUpper(req.SortOrder)
		if sortOrder != "DESC" {
			sortOrder = "ASC"
		}
		// フィールド別 ORDER BY 構築（NULL順序互換性を arrived_at で再現）
		switch req.SortField {
		case "product_name":
			if sortOrder == "DESC" {
				orderBy = "p.name DESC, o.order_id ASC"
			} else {
				orderBy = "p.name ASC, o.order_id ASC"
			}
		case "created_at":
			if sortOrder == "DESC" {
				orderBy = "o.created_at DESC, o.order_id ASC"
			} else {
				orderBy = "o.created_at ASC, o.order_id ASC"
			}
		case "shipped_status":
			if sortOrder == "DESC" {
				orderBy = "o.shipped_status DESC, o.order_id ASC"
			} else {
				orderBy = "o.shipped_status ASC, o.order_id ASC"
			}
		case "arrived_at":
			if sortOrder == "DESC" {
				// DESC: 有効(非NULL)を先, 時刻新しい順 -> arrived_at IS NOT NULL DESC, arrived_at DESC
				orderBy = "(o.arrived_at IS NOT NULL) DESC, o.arrived_at DESC, o.order_id ASC"
			} else {
				// ASC: NULLを先, 古い順 -> arrived_at IS NOT NULL ASC, arrived_at ASC
				orderBy = "(o.arrived_at IS NOT NULL) ASC, o.arrived_at ASC, o.order_id ASC"
			}
		case "order_id":
			fallthrough
		default:
			if sortOrder == "DESC" {
				orderBy = "o.order_id DESC"
			} else {
				orderBy = "o.order_id ASC"
			}
		}
		// COUNT（総件数）: ページング後も従来と同じ total を返すため
		var total int
		if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM orders WHERE user_id = ?", userID); err != nil {
			return nil, 0, err
		}
		// メイン取得（JOINでproduct_name取得+ORDER BY+LIMIT/OFFSET）
		query := fmt.Sprintf(`
			SELECT o.order_id, o.product_id, o.shipped_status, o.created_at, o.arrived_at,
			       p.name AS product_name
			FROM orders o
			JOIN products p ON o.product_id = p.product_id
			WHERE o.user_id = ?
			ORDER BY %s
			LIMIT ? OFFSET ?
		`, orderBy)
		type orderRow struct {
			OrderID       int          `db:"order_id"`
			ProductID     int          `db:"product_id"`
			ProductName   string       `db:"product_name"`
			ShippedStatus string       `db:"shipped_status"`
			CreatedAt     sql.NullTime `db:"created_at"`
			ArrivedAt     sql.NullTime `db:"arrived_at"`
		}
		var rows []orderRow
		if err := r.db.SelectContext(ctx, &rows, query, userID, req.PageSize, req.Offset); err != nil {
			return nil, 0, err
		}
		orders := make([]model.Order, 0, len(rows))
		for _, o := range rows {
			orders = append(orders, model.Order{
				OrderID:       int64(o.OrderID),
				ProductID:     o.ProductID,
				ProductName:   o.ProductName,
				ShippedStatus: o.ShippedStatus,
				CreatedAt:     o.CreatedAt.Time,
				ArrivedAt:     o.ArrivedAt,
			})
		}
		
		// キャッシュ保存
		r.cache.Store(cacheKey, &orderCacheEntry{orders: orders, total: total, expiry: time.Now().Add(cacheTTL)})
		
		return orders, total, nil
	}

	// 検索ありケース: 既存ロジック（全件取得→アプリ側フィルタ→ソート→ページング）を維持し互換性確保
	query := `
		SELECT o.order_id, o.product_id, o.shipped_status, o.created_at, o.arrived_at,
		       p.name AS product_name
		FROM orders o
		JOIN products p ON o.product_id = p.product_id
		WHERE o.user_id = ?
	`
	type orderRow struct {
		OrderID       int          `db:"order_id"`
		ProductID     int          `db:"product_id"`
		ProductName   string       `db:"product_name"`
		ShippedStatus string       `db:"shipped_status"`
		CreatedAt     sql.NullTime `db:"created_at"`
		ArrivedAt     sql.NullTime `db:"arrived_at"`
	}
	var ordersRaw []orderRow
	if err := r.db.SelectContext(ctx, &ordersRaw, query, userID); err != nil {
		return nil, 0, err
	}
	var orders []model.Order
	for _, o := range ordersRaw {
		if req.Type == "prefix" {
			if !strings.HasPrefix(o.ProductName, req.Search) {
				continue
			}
		} else {
			if !strings.Contains(o.ProductName, req.Search) {
				continue
			}
		}
		orders = append(orders, model.Order{
			OrderID:       int64(o.OrderID),
			ProductID:     o.ProductID,
			ProductName:   o.ProductName,
			ShippedStatus: o.ShippedStatus,
			CreatedAt:     o.CreatedAt.Time,
			ArrivedAt:     o.ArrivedAt,
		})
	}
	// 既存ソートロジック
	switch req.SortField {
	case "product_name":
		if strings.ToUpper(req.SortOrder) == "DESC" {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].ProductName > orders[j].ProductName })
		} else {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].ProductName < orders[j].ProductName })
		}
	case "created_at":
		if strings.ToUpper(req.SortOrder) == "DESC" {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].CreatedAt.After(orders[j].CreatedAt) })
		} else {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].CreatedAt.Before(orders[j].CreatedAt) })
		}
	case "shipped_status":
		if strings.ToUpper(req.SortOrder) == "DESC" {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].ShippedStatus > orders[j].ShippedStatus })
		} else {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].ShippedStatus < orders[j].ShippedStatus })
		}
	case "arrived_at":
		if strings.ToUpper(req.SortOrder) == "DESC" {
			sort.SliceStable(orders, func(i, j int) bool {
				if orders[i].ArrivedAt.Valid && orders[j].ArrivedAt.Valid { return orders[i].ArrivedAt.Time.After(orders[j].ArrivedAt.Time) }
				return orders[i].ArrivedAt.Valid
			})
		} else {
			sort.SliceStable(orders, func(i, j int) bool {
				if orders[i].ArrivedAt.Valid && orders[j].ArrivedAt.Valid { return orders[i].ArrivedAt.Time.Before(orders[j].ArrivedAt.Time) }
				return orders[j].ArrivedAt.Valid
			})
		}
	case "order_id":
		fallthrough
	default:
		if strings.ToUpper(req.SortOrder) == "DESC" {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].OrderID > orders[j].OrderID })
		} else {
			sort.SliceStable(orders, func(i, j int) bool { return orders[i].OrderID < orders[j].OrderID })
		}
	}
	total := len(orders)
	start := req.Offset
	end := req.Offset + req.PageSize
	if start > total { start = total }
	if end > total { end = total }
	result := orders[start:end]
	
	// キャッシュ保存
	r.cache.Store(cacheKey, &orderCacheEntry{orders: result, total: total, expiry: time.Now().Add(cacheTTL)})
	
	return result, total, nil
}

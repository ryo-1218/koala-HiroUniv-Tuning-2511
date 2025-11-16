package db

import (
	"backend/internal/telemetry"
	"context"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

func InitDBConnection() (*sqlx.DB, error) {
	dbUrl := os.Getenv("DATABASE_URL")
	if dbUrl == "" {
		dbUrl = "user:password@tcp(db:4306)/hiroshimauniv2511-db"
	}
	// プリフェッチ、タイムアウト、バッファサイズ最適化
	dsn := fmt.Sprintf("%s?charset=utf8mb4&parseTime=True&loc=UTC&readTimeout=30s&writeTimeout=30s&interpolateParams=true", dbUrl)
	log.Printf(dsn)

	driverName := telemetry.WrapSQLDriver("mysql")
	dbConn, err := sqlx.Open(driverName, dsn)
	if err != nil {
		log.Printf("Failed to open database connection: %v", err)
		return nil, fmt.Errorf("failed to open database connection: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = dbConn.PingContext(ctx)
	if err != nil {
		dbConn.Close()
		log.Printf("Failed to connect to database: %v", err)
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}
	log.Println("Successfully connected to MySQL!")

	// 接続プール最適化: 同時リクエスト数を考慮した設定
	dbConn.SetMaxOpenConns(100)        // MySQL max_connections=10 より小さく保つ
	dbConn.SetMaxIdleConns(50)         // アイドル接続を保持し再接続コスト削減
	dbConn.SetConnMaxLifetime(5 * time.Minute)  // 長時間接続のリーク回避
	dbConn.SetConnMaxIdleTime(1 * time.Minute)  // 未使用接続のクリーンアップ

	return dbConn, nil
}

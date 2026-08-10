package main

import (
	"context"
	"fmt"
	"os"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/yukihito-jokyu/DB-checker/test/integration/db"
	"github.com/yukihito-jokyu/DB-checker/test/integration/seed"
)

// デモ用DB初期化
func main() {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		fail(err)
	}
	for _, target := range targets {
		if err := seed.SeedDemo(context.Background(), target); err != nil {
			fail(err)
		}
		fmt.Printf("%s にデモ用テーブルを投入しました\n", target.Kind)
	}
}

// エラー終了
func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

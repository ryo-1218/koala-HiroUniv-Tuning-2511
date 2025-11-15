-- products 一覧クエリ最適化用インデックス
-- ORDER BY name, product_id / value / weight に対応
-- 前方一致 (name LIKE 'abc%') の高速化にも寄与
CREATE INDEX IF NOT EXISTS idx_products_name_product_id ON products (name, product_id);
CREATE INDEX IF NOT EXISTS idx_products_value_product_id ON products (value, product_id);
CREATE INDEX IF NOT EXISTS idx_products_weight_product_id ON products (weight, product_id);

-- 部分一致 (LIKE '%abc%') は通常インデックスが効かないため FULLTEXT 検討余地あり (別フェーズ)

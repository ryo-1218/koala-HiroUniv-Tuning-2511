-- products 一覧クエリ最適化用インデックス
-- ORDER BY name, product_id / value / weight に対応
-- 前方一致 (name LIKE 'abc%') の高速化にも寄与
CREATE INDEX IF NOT EXISTS idx_products_name_product_id ON products (name, product_id);
CREATE INDEX IF NOT EXISTS idx_products_value_product_id ON products (value, product_id);
CREATE INDEX IF NOT EXISTS idx_products_weight_product_id ON products (weight, product_id);

-- 部分一致 (LIKE '%abc%') は通常インデックスが効かないため FULLTEXT 検討余地あり (別フェーズ)
-- description に対する OR 条件最適化用（Index Merge を狙う）
-- TEXT カラムの全長インデックスはコストが高いため先頭 255 文字を対象
CREATE INDEX IF NOT EXISTS idx_products_description_product_id ON products (description(255), product_id);

-- orders 一覧クエリ最適化用インデックス
-- ListOrders の WHERE user_id = ? と各種 ORDER BY に対応
CREATE INDEX IF NOT EXISTS idx_orders_user_created ON orders (user_id, created_at, order_id);
CREATE INDEX IF NOT EXISTS idx_orders_user_status ON orders (user_id, shipped_status, order_id);
CREATE INDEX IF NOT EXISTS idx_orders_user_arrived ON orders (user_id, arrived_at, order_id);
CREATE INDEX IF NOT EXISTS idx_orders_user_id ON orders (user_id, order_id);

-- GetShippingOrders 用 (shipped_status = 'shipping' でフィルタ)
CREATE INDEX IF NOT EXISTS idx_orders_shipping_status ON orders (shipped_status);

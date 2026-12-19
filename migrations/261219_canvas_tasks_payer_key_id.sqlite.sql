-- 98 号票(Agent 面):canvas_tasks 加付费 key 列 payer_key_id(桌面 SQLite
-- 侧;列语义见同主干 .sql 侧注释)。SQLite 的 ADD COLUMN 带 NOT NULL 约束
-- 时必须给常量默认值,缺省 0 与 MySQL 侧一致。
--
-- 本文件是留底,从不执行(ADR 0008):运行时加列由 internal/canvastask 的
-- EnsureSchema 幂等自愈(PRAGMA table_info 检查后 ALTER)。
ALTER TABLE canvas_tasks ADD COLUMN payer_key_id INTEGER NOT NULL DEFAULT 0;

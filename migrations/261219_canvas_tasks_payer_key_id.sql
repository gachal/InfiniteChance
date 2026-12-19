-- 98 号票(Agent 面):canvas_tasks 加付费 key 列 payer_key_id —— 0 = 界面
-- 任务(照旧服务级 key 池),>0 = agent 任务,worker 按调用方凭据发上游
-- 调用,预扣/结算/退款全记调用方额度(网关异步任务读取按 key 校验归属,
-- 任务整段生命周期必须用同一把 key)。缺省 0:存量行零迁移即保语义(全部
-- 读作界面任务)。明文 key 不落库(API key 只存哈希,AGENTS.md 硬性约束
-- 1),本列只记 key id 供审计与 Agent 面按调用方收窄任务读。
--
-- 本文件是留底,从不执行(ADR 0008):运行时加列由 internal/canvastask 的
-- EnsureSchema 幂等自愈(information_schema 检查后 ALTER)。
ALTER TABLE canvas_tasks ADD COLUMN payer_key_id BIGINT UNSIGNED NOT NULL DEFAULT 0;

-- 98 号票(Agent 面):api_keys 加作用域开关列 agent_enabled —— 0 = 只能走
-- 中转面 /v1,1 = 另可进入画布服务的 /agent/v1 与 /mcp(Agent 面的鉴权面)。
-- 缺省 0:存量 key 不因升级自动获得画布库的读写权,开通走管理台 key 页
-- (PUT /admin/keys/:id/agent)。开关只是许可,key 能不能用仍由
-- expires_at / revoked_at 裁决。
--
-- 本文件是留底,从不执行(ADR 0008):运行时加列由 internal/apikey 的
-- EnsureSchema 幂等自愈(information_schema 检查后 ALTER)。
ALTER TABLE api_keys ADD COLUMN agent_enabled TINYINT NOT NULL DEFAULT 0;

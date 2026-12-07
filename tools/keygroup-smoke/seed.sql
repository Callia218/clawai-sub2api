-- Executed once, in the disposable database, after the app created its own schema.
-- No API keys, usage rows, balances owed, or cache entries are manufactured by this script.
BEGIN;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE keygroup_smoke_login (password text NOT NULL);
INSERT INTO keygroup_smoke_login VALUES (encode(gen_random_bytes(24), 'hex'));
INSERT INTO users (id,email,password_hash,role,balance,concurrency,restrict_public_groups,balance_notify_enabled)
SELECT 5000,'keygroup-user@example.invalid',crypt(password,gen_salt('bf',6)),'user',10,16,true,false FROM keygroup_smoke_login;

-- Each group's explicit mapping and allowlist expose exactly one synthetic model.
-- Prices are USD per token; no price in the local fallback catalog matches these IDs.
WITH specs(id, model, mult, inp, outp) AS (VALUES
    (5101,'keygroup-model-a',1.5,0.000010,0.000020),
    (5102,'keygroup-model-b',2.5,0.000030,0.000050),
    (5103,'keygroup-model-c',3.0,0.000070,0.000110),
    (5104,'keygroup-model-d',4.0,0.000130,0.000170))
INSERT INTO groups (id,name,platform,rate_multiplier,is_exclusive,model_allowlist,model_pricing)
SELECT id,model,'anthropic',mult,true,
    jsonb_build_object('enabled',true,'models',jsonb_build_array(model)),
    jsonb_build_array(jsonb_build_object('platform','anthropic','models',jsonb_build_array(model),'billing_mode','token','input_price',inp,'output_price',outp))
FROM specs;
INSERT INTO user_allowed_groups(user_id,group_id) VALUES (5000,5101),(5000,5102),(5000,5103);
INSERT INTO accounts(id,name,platform,type,credentials,concurrency,schedulable)
SELECT id+100,name,'anthropic','apikey',jsonb_build_object(
   'api_key',encode(gen_random_bytes(24),'hex'),
   'base_url','http://127.0.0.1:'||(18080+id-5100)::text,
   'model_mapping',jsonb_build_object(name,name)),8,true FROM groups WHERE id BETWEEN 5101 AND 5104;
INSERT INTO account_groups(account_id,group_id) VALUES (5201,5101),(5202,5102),(5203,5103),(5204,5104);
COMMIT;

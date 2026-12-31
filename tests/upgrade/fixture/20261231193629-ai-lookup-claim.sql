-- acme's answered lookup was asked by a try that has ended; the older one names no try.
UPDATE ai_lookup_calls SET claim_token = md5('aic-acme-1')::uuid WHERE id = md5('lkc-acme-ok')::uuid;

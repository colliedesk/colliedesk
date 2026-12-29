-- acme's first suggestion says what the customer asks for; the older ones have no needs.
UPDATE ai_triage_suggestions SET needs = '["Checkout answers with an error", "Send the invoice again"]'
    WHERE id = md5('ats-acme-1')::uuid;

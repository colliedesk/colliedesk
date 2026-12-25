-- The app tells the second help centers apart by name; the primaries keep none (the title shows).
UPDATE help_centers SET name = 'Hardware' WHERE id = md5('hc-acme-2')::uuid;
UPDATE help_centers SET name = 'Mobile' WHERE id = md5('hc-beta-2')::uuid;

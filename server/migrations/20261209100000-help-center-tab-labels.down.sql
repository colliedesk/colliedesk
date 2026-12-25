-- An older image shows the translated Home and Solutions; the labels set since the upgrade are
-- lost.
ALTER TABLE help_centers DROP COLUMN IF EXISTS home_label,
    DROP COLUMN IF EXISTS solutions_label;

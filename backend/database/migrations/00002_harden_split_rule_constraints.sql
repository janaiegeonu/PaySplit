-- +goose Up

ALTER TABLE split_rules
ADD CONSTRAINT split_rules_percentage_non_null_check
CHECK (
    allocation_type <> 'percentage'
    OR percentage_basis_points IS NOT NULL
);


-- +goose Down

ALTER TABLE split_rules
DROP CONSTRAINT split_rules_percentage_non_null_check;
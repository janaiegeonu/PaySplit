-- +goose Up
-- Nullable for historical records that predate the simulator; new executions write both.
ALTER TABLE split_allocations
 ADD COLUMN execution_order INTEGER,
 ADD COLUMN available_before_kobo BIGINT,
 ADD CONSTRAINT split_allocation_order_and_funds_check CHECK (
   (execution_order IS NULL AND available_before_kobo IS NULL)
   OR (execution_order IS NOT NULL AND execution_order > 0
      AND available_before_kobo IS NOT NULL AND available_before_kobo >= 0
      AND allocated_amount_kobo <= available_before_kobo)
 );
CREATE UNIQUE INDEX split_allocation_execution_order_idx
 ON split_allocations(split_execution_id,execution_order) WHERE execution_order IS NOT NULL;
-- +goose Down
DROP INDEX split_allocation_execution_order_idx;
ALTER TABLE split_allocations DROP CONSTRAINT split_allocation_order_and_funds_check,
 DROP COLUMN available_before_kobo, DROP COLUMN execution_order;

-- Rollback: Remove recurring expenses and budgets
DROP INDEX IF EXISTS idx_budgets_tenant;
DROP INDEX IF EXISTS idx_recurring_tenant;
DROP TABLE IF EXISTS budgets;
DROP TABLE IF EXISTS recurring_expenses;

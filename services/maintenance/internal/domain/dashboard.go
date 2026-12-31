package domain

// DashboardStats sind Zählwerte über den gesamten Mandanten.
type DashboardStats struct {
	TotalPlans        int64 `json:"total_plans"`
	ActivePlans       int64 `json:"active_plans"`
	PlansDue          int64 `json:"plans_due"`
	TasksOpen         int64 `json:"tasks_open"`
	TasksOverdue      int64 `json:"tasks_overdue"`
	RepairsPending    int64 `json:"repairs_pending"`
	RepairsInProgress int64 `json:"repairs_in_progress"`
	TestsThisMonth    int64 `json:"tests_this_month"`
	TestsTotal        int64 `json:"tests_total"`
	TestsOverdue      int64 `json:"tests_overdue"`
}

type Dashboard struct {
	Stats DashboardStats `json:"stats"`
	// Locks sind bestehende Sperrgründe sowie Sperren, die noch aufzuheben sind.
	Locks []EquipmentLock `json:"locks"`
	// LocksVerified ist false, wenn der Stand nicht mit dem Inventar abgeglichen ist.
	LocksVerified bool `json:"locks_verified"`
}

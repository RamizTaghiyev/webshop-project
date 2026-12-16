package db

// Enum values stored in the database (they match the CHECK constraints in db/migrations).

// products.status
const (
	ProductDraft     = "DRAFT"
	ProductPublished = "PUBLISHED"
	ProductArchived  = "ARCHIVED"
)

// orders.status
const (
	OrderPending  = "PENDING"
	OrderPaid     = "PAID"
	OrderExpired  = "EXPIRED"
	OrderRefunded = "REFUNDED"
)

// product_files.access_level
const (
	AccessAdminOnly        = "ADMIN_ONLY"
	AccessPublic           = "PUBLIC"
	AccessPurchaseRequired = "PURCHASE_REQUIRED"
)

// product_files.upload_status
const (
	FilePending  = "PENDING"
	FileReady    = "READY"
	FileRejected = "REJECTED"
)

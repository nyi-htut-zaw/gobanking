package domain

// CustomerFilter defines search and filter parameters for customer queries.
type CustomerFilter struct {
	KYCStatus  *KYCStatus
	Status     *CustomerStatus
	Search     string
	Pagination PaginationParams
}

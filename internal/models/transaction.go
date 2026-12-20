package models

type TransactionRequest struct {
	UserID   int     `json:"user_id"`
	Title    string  `json:"title"`
	Amount   float64 `json:"amount"`
	Type     string  `json:"type"`     // "INCOME" veya "EXPENSE"
	Category string  `json:"category"` // "Market", "Maaş" vb.
}
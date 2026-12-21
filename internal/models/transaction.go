package models

type TransactionRequest struct {
	UserID         int     `json:"user_id"`
	Title          string  `json:"title"`
	Amount         float64 `json:"amount"`
	Currency       string  `json:"currency"` // "TRY", "EUR", "USD", "GBP"
	OriginalAmount float64 `json:"original_amount,omitempty"`
	ExchangeRate   float64 `json:"exchange_rate,omitempty"`
	Type           string  `json:"type"`     // "INCOME" veya "EXPENSE"
	Category       string  `json:"category"` // "Market", "Maaş" vb.
}

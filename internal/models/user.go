package models

type IndividualRegisterRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type CorporateRegisterRequest struct {
	FullName    string `json:"full_name"` // Yetkili kişi adı soyadı
	Email       string `json:"email"`
	Password    string `json:"password"`
	CompanyName string `json:"company_name"`
	TaxNumber   string `json:"tax_number"`
	TaxOffice   string `json:"tax_office"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

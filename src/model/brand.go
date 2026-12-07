package model

const DefaultProductName = "Yearning"

// Brand contains only public presentation settings, including on the login page.
type Brand struct {
	ProductName      string `json:"product_name"`
	LoginDescription string `json:"login_description"`
	Logo             string `json:"logo"`
	Favicon          string `json:"favicon"`
}

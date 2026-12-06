package services

import "pams/internal/models"

// paymentLabels name payment methods in audit summaries.
var paymentLabels = map[string]string{
	models.PaymentCash: "cash",
	models.PaymentUPI:  "UPI",
	"":                 "not recorded",
}

variable "database_estimate_receipt" {
  type        = string
  description = "Fresh consent.receipt from an explicitly approved public database estimate."
  sensitive   = true
  ephemeral   = true
  default     = null
}

variable "database_estimate_option_code" {
  type        = string
  description = "consent.option_code from the same approved estimate."
  sensitive   = true
  ephemeral   = true
  default     = null
}

package main

import (
	"fmt"
	"os"
)

func main() {
	source := os.Getenv("CRM_SOURCE")
	if source == "" {
		source = "fixtures"
	}
	fmt.Printf("topmd-crm seed placeholder (CRM_SOURCE=%s) — demo data seeding will be implemented in CRM-2\n", source)
}

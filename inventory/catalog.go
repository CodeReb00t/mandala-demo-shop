package main

// catalog is the fake product list the service starts with.
func catalog() []Product {
	return []Product{
		// Everyday items.
		{SKU: "TEA-ASSAM-250", Name: "Assam Tea 250g", PricePaise: 24900, Stock: 1_000_000},
		{SKU: "MUG-STEEL", Name: "Steel Mug", PricePaise: 39950, Stock: 1_000_000},
		{SKU: "KURTA-COTTON-M", Name: "Cotton Kurta (M)", PricePaise: 89900, Stock: 1_000_000},
		{SKU: "NOTEBOOK-A5", Name: "A5 Notebook", PricePaise: 4500, Stock: 1_000_000},
		{SKU: "HEADPHONES-BT", Name: "Bluetooth Headphones", PricePaise: 129900, Stock: 1_000_000},
		{SKU: "SPICE-BOX", Name: "Masala Dabba Spice Box", PricePaise: 59900, Stock: 1_000_000},
		{SKU: "BOTTLE-COPPER", Name: "Copper Water Bottle", PricePaise: 79900, Stock: 1_000_000},
		{SKU: "DIARY-2027", Name: "2027 Diary", PricePaise: 19900, Stock: 1_000_000},

		// Sale items.
		{SKU: "SALE-CHAI-MASALA", Name: "Chai Masala 100g (Sale)", PricePaise: 1899, Stock: 1_000_000},
		{SKU: "SALE-INCENSE", Name: "Sandalwood Incense (Sale)", PricePaise: 6999, Stock: 1_000_000},
		{SKU: "SALE-SOAP-NEEM", Name: "Neem Soap 3-pack (Sale)", PricePaise: 7449, Stock: 1_000_000},
		{SKU: "SALE-BOOKMARK", Name: "Brass Bookmark (Sale)", PricePaise: 1999, Stock: 1_000_000},
		{SKU: "SALE-COASTERS", Name: "Jute Coasters (Sale)", PricePaise: 14999, Stock: 1_000_000},

		// Limited drop.
		{SKU: "LTD-SNEAKER-DROP", Name: "Limited Edition Sneakers", PricePaise: 499900, Stock: 25},
	}
}

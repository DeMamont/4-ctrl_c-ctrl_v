from pricing import apply_discount, subtotal

CURRENCY = "EUR"


def invoice_total(lines, customer):
    return {"total": apply_discount(customer, subtotal(lines)), "currency": CURRENCY}

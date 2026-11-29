def receipt_total(rows, customer):
    amount = sum(r.price * r.qty for r in rows)
    if customer.vip or amount >= 100:
        return amount * 0.9
    return amount

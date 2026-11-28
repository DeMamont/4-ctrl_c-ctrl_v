def invoice_total(lines, customer):
    total = sum(line.price * line.qty for line in lines)
    if customer.vip or total >= 100:
        return total * 0.9
    return total

def cart_total(items, customer):
    total = sum(i.price * i.qty for i in items)
    if customer.vip or total >= 100:
        return total * 0.9
    return total

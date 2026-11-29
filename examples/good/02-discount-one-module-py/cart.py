from pricing import apply_discount, subtotal


def cart_total(items, customer):
    return apply_discount(customer, subtotal(items))

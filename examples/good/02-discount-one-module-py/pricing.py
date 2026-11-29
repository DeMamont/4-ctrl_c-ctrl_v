VIP_THRESHOLD = 100
VIP_FACTOR = 0.9


def subtotal(lines):
    return sum(line.price * line.qty for line in lines)


def qualifies_for_discount(customer, total):
    return customer.vip or total >= VIP_THRESHOLD


def apply_discount(customer, total):
    if qualifies_for_discount(customer, total):
        return total * VIP_FACTOR
    return total

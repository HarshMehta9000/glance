def calculate_total(items, tax_rate):
    """Real signature: TWO args. The diff calls it with one -> blocker."""
    subtotal = sum(i.price for i in items)
    return subtotal * (1 + tax_rate)

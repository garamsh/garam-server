/**
 * The largest file an order carries, attached or a result: the
 * platform's own limit (`platform/internal/product/order.go`
 * MaxFileBytes), which the console checks before it sends a byte.
 */
export const MAX_FILE_BYTES = 8 * 1024 * 1024;

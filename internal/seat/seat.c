#include <stdint.h>
#include "seat.h"
#include "_cgo_export.h"

static void enable_seat(struct libseat *seat, void *data) {
	dttySeatEnable((uintptr_t)data);
}

static void disable_seat(struct libseat *seat, void *data) {
	dttySeatDisable((uintptr_t)data);
}

static const struct libseat_seat_listener listener = {
	.enable_seat = enable_seat,
	.disable_seat = disable_seat,
};

struct libseat *dtty_open_seat(uintptr_t handle) {
	return libseat_open_seat(&listener, (void *)handle);
}

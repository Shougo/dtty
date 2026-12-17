#include "input.h"
#include "_cgo_export.h"

static int open_restricted(const char *path, int flags, void *data) {
	return dttyInputOpen((uintptr_t)data, (char *)path, flags);
}

static void close_restricted(int fd, void *data) {
	dttyInputClose((uintptr_t)data, fd);
}

static const struct libinput_interface iface = {
	.open_restricted = open_restricted,
	.close_restricted = close_restricted,
};

struct libinput *dtty_input_new(struct udev *udev, uintptr_t handle) {
	return libinput_udev_create_context(&iface, (void *)handle, udev);
}

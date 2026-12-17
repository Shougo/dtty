#include <libinput.h>
#include <libudev.h>
#include <stdint.h>

struct libinput *dtty_input_new(struct udev *udev, uintptr_t handle);

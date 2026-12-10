#ifndef DTTY_SDL_H
#define DTTY_SDL_H

#include <SDL3/SDL.h>

// Flattened view of the SDL_Event union fields dtty uses.
typedef struct {
	Uint32 type;
	Uint64 age_ns; // how long the event waited in SDL's queue
	SDL_Keycode key;
	SDL_Keycode typed; // the character the key types with Shift/CapsLock/AltGr applied
	SDL_Keycode unshifted; // the character the key types with no modifiers
	SDL_Keymod mod;
	int repeat;
	Uint32 keyboard;   // SDL_KeyboardID of a key event
	int scancode;      // of a key event
	Uint64 timestamp;  // the event's SDL timestamp, in ns
	int edit_start;  // SDL_EVENT_TEXT_EDITING: cursor, in characters
	int edit_length; // SDL_EVENT_TEXT_EDITING: selected characters
	float x, y;
	float mouse_x, mouse_y; // SDL_EVENT_MOUSE_WHEEL: pointer position
	int button;
	Uint32 state;
} dtty_event;

void dtty_flatten(const SDL_Event *e, dtty_event *o);
char *dtty_event_text(const SDL_Event *e);
bool dtty_set_text_input_area(SDL_Window *w, int x, int y, int width, int height, int cursor);
bool dtty_init(const char *app_id);
void dtty_wake(void);
Uint32 dtty_get_wake_type(void);
int dtty_wait(SDL_Event *e);
int dtty_poll(SDL_Event *e);
int dtty_wait_timeout(SDL_Event *e, int ms);
char *dtty_clipboard_text(void);
char *dtty_primary_selection_text(void);
bool dtty_preload_gl(void);
SDL_Window *dtty_create_window(const char *title, int w, int h, bool gl);
void dtty_fill(SDL_Renderer *r, int x, int y, int w, int h, Uint32 rgb);
SDL_Texture *dtty_create_texture(SDL_Renderer *r, int access, int w, int h);
bool dtty_update(SDL_Texture *t, int x, int y, int w, int h, const void *pix, int pitch);
bool dtty_blit(SDL_Renderer *r, SDL_Texture *t, int w, int h);
void dtty_clear(SDL_Renderer *r, int x, int y, int w, int h);
bool dtty_blit_layer(SDL_Renderer *r, SDL_Texture *t, int w, int h, bool premultiplied);
SDL_Texture *dtty_create_image(SDL_Renderer *r, int w, int h, const void *pix);
bool dtty_draw_image(SDL_Renderer *r, SDL_Texture *t,
	float sx, float sy, float sw, float sh, int dx, int dy, int dw, int dh);
void dtty_guess_scale(float *scale, float *density);
float dtty_pixel_density(SDL_Window *w);
bool dtty_key_up_queued(int scancode);
bool dtty_set_clipboard_text(const char *text, bool primary);
// dtty_set_pointer sets the mouse pointer: 0 the arrow, 1 the I-beam,
// 2 the hand shown over links.
void dtty_set_pointer(int kind);

#endif

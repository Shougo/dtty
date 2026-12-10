// C helpers for dtty's SDL3 window, ported from ng. Kept in C because
// SDL_Event is a union and several SDL macros are not usable from cgo
// directly.
#include <string.h>
#include "sdl.h"

void dtty_flatten(const SDL_Event *e, dtty_event *o) {
	memset(o, 0, sizeof(*o));
	o->type = e->type;
	Uint64 now = SDL_GetTicksNS();
	o->age_ns = now > e->common.timestamp ? now - e->common.timestamp : 0;
	o->timestamp = e->common.timestamp;
	switch (e->type) {
	case SDL_EVENT_KEY_DOWN:
	case SDL_EVENT_KEY_UP:
		o->key = e->key.key;
		o->mod = e->key.mod;
		// e->key.key does not include Shift (Shift+; is ';'). Ask the
		// keyboard layout what the key types with the modifiers that
		// change characters.
		o->typed = SDL_GetKeyFromScancode(e->key.scancode,
			e->key.mod & (SDL_KMOD_SHIFT | SDL_KMOD_CAPS | SDL_KMOD_MODE), false);
		o->unshifted = SDL_GetKeyFromScancode(e->key.scancode, SDL_KMOD_NONE, false);
		o->repeat = e->key.repeat;
		o->keyboard = e->key.which;
		o->scancode = (int)e->key.scancode;
		break;
	case SDL_EVENT_TEXT_EDITING:
		o->edit_start = e->edit.start;
		o->edit_length = e->edit.length;
		break;
	case SDL_EVENT_MOUSE_BUTTON_DOWN:
	case SDL_EVENT_MOUSE_BUTTON_UP:
		o->x = e->button.x;
		o->y = e->button.y;
		o->button = e->button.button;
		// Mouse events carry no modifiers; these are the current ones.
		o->mod = SDL_GetModState();
		break;
	case SDL_EVENT_MOUSE_MOTION:
		o->x = e->motion.x;
		o->y = e->motion.y;
		o->state = e->motion.state;
		o->mod = SDL_GetModState();
		break;
	case SDL_EVENT_MOUSE_WHEEL:
		o->mouse_x = e->wheel.mouse_x;
		o->mouse_y = e->wheel.mouse_y;
		o->mod = SDL_GetModState();
		o->x = e->wheel.x;
		o->y = e->wheel.y;
		if (e->wheel.direction == SDL_MOUSEWHEEL_FLIPPED) {
			o->x = -o->x;
			o->y = -o->y;
		}
		break;
	}
}

// Text of a text input (committed) or text editing (preedit) event, of
// any length (an input method may commit a whole sentence).
char *dtty_event_text(const SDL_Event *e) {
	const char *t = NULL;
	if (e->type == SDL_EVENT_TEXT_INPUT)
		t = e->text.text;
	else if (e->type == SDL_EVENT_TEXT_EDITING)
		t = e->edit.text;
	return t ? SDL_strdup(t) : NULL;
}

// Tells the input method where the text being composed is, in window
// coordinates, so that it puts its candidate window there. cursor is the
// offset of the text cursor from x.
bool dtty_set_text_input_area(SDL_Window *w, int x, int y, int width, int height, int cursor) {
	SDL_Rect r = { x, y, width, height };
	return SDL_SetTextInputArea(w, &r, cursor);
}

static Uint32 dtty_wake_type = 0;

// SDL's Wayland backend takes the Compose locale from the first of
// LC_ALL, LC_CTYPE and LANG that is set, even to the empty string, which
// POSIX treats as unset; xkbcommon then reports "couldn't find a Compose
// file for locale """ and dead keys and the Compose key do nothing. Drop
// the empty ones from SDL's copy of the environment (which SDL_getenv
// reads) so that the next one is used. The program's environment is not
// changed.
static void dtty_drop_empty_locale(void) {
	static const char *const names[] = { "LC_ALL", "LC_CTYPE", "LANG" };
	SDL_Environment *env = SDL_GetEnvironment();
	if (!env)
		return;
	for (int i = 0; i < (int)SDL_arraysize(names); i++) {
		const char *v = SDL_GetEnvironmentVariable(env, names[i]);
		if (v && !*v)
			SDL_UnsetEnvironmentVariable(env, names[i]);
	}
}

bool dtty_init(const char *app_id) {
	dtty_drop_empty_locale();
	// The identifier becomes the Wayland app_id and the X11 WM_CLASS.
	SDL_SetAppMetadata("dtty", NULL, app_id);
	// Prefer Wayland, then X11. SDL may otherwise pick XWayland on
	// compositors without the FIFO protocols (a concern for games that
	// present with vsync, which dtty does not), and XWayland made SDL's
	// startup about 100 ms slower in traces. A SDL_VIDEO_DRIVER
	// environment variable still takes precedence over this hint.
#ifdef __linux__
	SDL_SetHint(SDL_HINT_VIDEO_DRIVER, "wayland,x11");
#endif
	// dtty draws the preedit text itself, at the cursor with its own
	// glyphs; the input method still draws its candidate window.
	SDL_SetHint(SDL_HINT_IME_IMPLEMENTED_UI, "composition");
	// Closing the window sends SDL_EVENT_WINDOW_CLOSE_REQUESTED; without
	// this SDL also adds SDL_EVENT_QUIT for the last window. SDL_EVENT_QUIT
	// still comes for signals.
	SDL_SetHint(SDL_HINT_QUIT_ON_LAST_WINDOW_CLOSE, "0");
	if (!SDL_Init(SDL_INIT_VIDEO))
		return false;
	dtty_wake_type = SDL_RegisterEvents(1);
	return dtty_wake_type != 0;
}

// dtty_wake may be called from any thread.
void dtty_wake(void) {
	SDL_Event e;
	SDL_zero(e);
	e.type = dtty_wake_type;
	SDL_PushEvent(&e);
}

Uint32 dtty_get_wake_type(void) { return dtty_wake_type; }

int dtty_wait(SDL_Event *e) { return SDL_WaitEvent(e) ? 1 : 0; }
int dtty_poll(SDL_Event *e) { return SDL_PollEvent(e) ? 1 : 0; }
int dtty_wait_timeout(SDL_Event *e, int ms) { return SDL_WaitEventTimeout(e, ms) ? 1 : 0; }

// dtty_preload_gl loads the OpenGL library before the window exists when
// the renderer will be OpenGL (SDL_RENDER_DRIVER unset or naming opengl
// first). On Wayland this runs eglInitialize (SDL_EGL_LoadLibrary), the
// Mesa driver start that took about 130 ms of SDL_CreateRenderer, so it
// can overlap with loading the fonts. The caller unloads it at exit.
bool dtty_preload_gl(void) {
	const char *r = SDL_GetHint(SDL_HINT_RENDER_DRIVER);
	if (r && *r && !(SDL_strncmp(r, "opengl", 6) == 0 && (r[6] == '\0' || r[6] == ',')))
		return false;
	return SDL_GL_LoadLibrary(NULL);
}

// dtty_create_window creates the hidden window. With gl it is created as
// an OpenGL window, which the OpenGL renderer would otherwise reconfigure
// it to be.
SDL_Window *dtty_create_window(const char *title, int w, int h, bool gl) {
	SDL_WindowFlags f = SDL_WINDOW_RESIZABLE | SDL_WINDOW_HIGH_PIXEL_DENSITY | SDL_WINDOW_HIDDEN;
	if (gl)
		f |= SDL_WINDOW_OPENGL;
	return SDL_CreateWindow(title, w, h, f);
}

void dtty_fill(SDL_Renderer *r, int x, int y, int w, int h, Uint32 rgb) {
	SDL_SetRenderDrawColor(r, (rgb >> 16) & 0xff, (rgb >> 8) & 0xff, rgb & 0xff, 0xff);
	SDL_FRect rect = { (float)x, (float)y, (float)w, (float)h };
	SDL_RenderFillRect(r, &rect);
}

SDL_Texture *dtty_create_texture(SDL_Renderer *r, int access, int w, int h) {
	SDL_Texture *t = SDL_CreateTexture(r, SDL_PIXELFORMAT_RGBA32, access, w, h);
	if (t) {
		SDL_SetTextureBlendMode(t, SDL_BLENDMODE_BLEND);
		SDL_SetTextureScaleMode(t, SDL_SCALEMODE_NEAREST);
	}
	return t;
}

bool dtty_update(SDL_Texture *t, int x, int y, int w, int h, const void *pix, int pitch) {
	SDL_Rect rect = { x, y, w, h };
	return SDL_UpdateTexture(t, &rect, pix, pitch);
}

bool dtty_blit(SDL_Renderer *r, SDL_Texture *t, int w, int h) {
	SDL_FRect rect = { 0, 0, (float)w, (float)h };
	SDL_SetTextureBlendMode(t, SDL_BLENDMODE_NONE);
	bool ok = SDL_RenderTexture(r, t, &rect, &rect);
	SDL_SetTextureBlendMode(t, SDL_BLENDMODE_BLEND);
	return ok;
}

// dtty_clear makes a rectangle of the render target transparent.
void dtty_clear(SDL_Renderer *r, int x, int y, int w, int h) {
	SDL_BlendMode old;
	SDL_GetRenderDrawBlendMode(r, &old);
	SDL_SetRenderDrawBlendMode(r, SDL_BLENDMODE_NONE);
	SDL_SetRenderDrawColor(r, 0, 0, 0, 0);
	SDL_FRect rect = { (float)x, (float)y, (float)w, (float)h };
	SDL_RenderFillRect(r, &rect);
	SDL_SetRenderDrawBlendMode(r, old);
}

// dtty_blit_layer draws a layer texture over what is drawn: the cell
// backgrounds (straight alpha, each texel opaque or transparent) or the
// text (premultiplied: glyphs blended onto a transparent texture leave
// their color multiplied by their coverage).
bool dtty_blit_layer(SDL_Renderer *r, SDL_Texture *t, int w, int h, bool premultiplied) {
	SDL_FRect rect = { 0, 0, (float)w, (float)h };
	SDL_SetTextureBlendMode(t, premultiplied ? SDL_BLENDMODE_BLEND_PREMULTIPLIED : SDL_BLENDMODE_BLEND);
	bool ok = SDL_RenderTexture(r, t, &rect, &rect);
	SDL_SetTextureBlendMode(t, SDL_BLENDMODE_BLEND);
	return ok;
}

// dtty_create_image makes a texture of an RGBA image, scaled smoothly.
SDL_Texture *dtty_create_image(SDL_Renderer *r, int w, int h, const void *pix) {
	SDL_Texture *t = SDL_CreateTexture(r, SDL_PIXELFORMAT_RGBA32, SDL_TEXTUREACCESS_STATIC, w, h);
	if (!t)
		return NULL;
	SDL_SetTextureBlendMode(t, SDL_BLENDMODE_BLEND);
	SDL_SetTextureScaleMode(t, SDL_SCALEMODE_LINEAR);
	if (!SDL_UpdateTexture(t, NULL, pix, w * 4)) {
		SDL_DestroyTexture(t);
		return NULL;
	}
	return t;
}

bool dtty_draw_image(SDL_Renderer *r, SDL_Texture *t,
		float sx, float sy, float sw, float sh, int dx, int dy, int dw, int dh) {
	SDL_FRect src = { sx, sy, sw, sh };
	SDL_FRect dst = { (float)dx, (float)dy, (float)dw, (float)dh };
	return SDL_RenderTexture(r, t, &src, &dst);
}

// dtty_guess_scale guesses, before the window exists, the display scale
// (SDL_GetWindowDisplayScale) and pixel density a new window will have.
// On Wayland the output scale is the pixel density of the desktop mode
// and the content scale is 1; SDL gives a new window the largest output
// scale (Wayland_CreateWindow). On X11 the content scale comes from
// Xft.dpi and the density is 1.
void dtty_guess_scale(float *scale, float *density) {
	*scale = 1;
	*density = 1;
	int n = 0;
	SDL_DisplayID *ids = SDL_GetDisplays(&n);
	if (!ids)
		return;
	for (int i = 0; i < n; i++) {
		float c = SDL_GetDisplayContentScale(ids[i]), p = 1;
		const SDL_DisplayMode *m = SDL_GetDesktopDisplayMode(ids[i]);
		if (m && m->pixel_density > 0)
			p = m->pixel_density;
		if (c <= 0)
			c = 1;
		if (i == 0 || c * p > *scale) {
			*scale = c * p;
			*density = p;
		}
	}
	SDL_free(ids);
}

float dtty_pixel_density(SDL_Window *w) {
	float d = SDL_GetWindowPixelDensity(w);
	return d > 0 ? d : 1.0f;
}

// Returns the clipboard text (free with SDL_free), or NULL.
char *dtty_clipboard_text(void) {
	if (!SDL_HasClipboardText())
		return NULL;
	return SDL_GetClipboardText();
}

// dtty_key_up_queued reports whether the release of the key with this
// scancode is already waiting in the event queue.
bool dtty_key_up_queued(int scancode) {
	SDL_Event ev[64];
	int n = SDL_PeepEvents(ev, 64, SDL_PEEKEVENT, SDL_EVENT_KEY_UP, SDL_EVENT_KEY_UP);
	for (int i = 0; i < n; i++) {
		if ((int)ev[i].key.scancode == scancode)
			return true;
	}
	return false;
}

// Returns the primary selection (free with SDL_free), or NULL.
char *dtty_primary_selection_text(void) {
	if (!SDL_HasPrimarySelectionText())
		return NULL;
	return SDL_GetPrimarySelectionText();
}

// Sets the clipboard, or the primary selection, to text.
bool dtty_set_clipboard_text(const char *text, bool primary) {
	return primary ? SDL_SetPrimarySelectionText(text) : SDL_SetClipboardText(text);
}

// Sets the mouse pointer: the arrow (0), the I-beam (1) or the hand
// over a link (2).
void dtty_set_pointer(int kind) {
	static SDL_Cursor *cursors[3];
	static const SDL_SystemCursor ids[3] = {
		SDL_SYSTEM_CURSOR_DEFAULT,
		SDL_SYSTEM_CURSOR_TEXT,
		SDL_SYSTEM_CURSOR_POINTER,
	};
	if (kind < 0 || kind > 2)
		kind = 0;
	if (!cursors[kind])
		cursors[kind] = SDL_CreateSystemCursor(ids[kind]);
	if (cursors[kind])
		SDL_SetCursor(cursors[kind]);
}

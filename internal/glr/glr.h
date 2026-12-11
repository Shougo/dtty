#ifndef GLR_H
#define GLR_H

// glr draws textured and solid rectangles with OpenGL 3.3 core, one
// instanced draw call per batch. It loads the GL functions it uses
// through a getProcAddress function that the caller passes (with SDL,
// SDL_GL_GetProcAddress), so it needs no GL headers or libraries.

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

typedef void *(*glr_getproc)(const char *name);

// glr_inst is one rectangle; it must match Instance in glr.go.
typedef struct {
	float dst[4];     // x, y, w, h in target pixels
	float src[4];     // x, y, w, h in texels (textured only)
	uint8_t color[4]; // RGBA, multiplies the texel
	float textured;   // 0: fill with color, 1: texel times color
} glr_inst;

// glr_load loads the GL functions; it returns the name of the first one
// missing, or NULL.
const char *glr_load(glr_getproc get);
const char *glr_string(int which); // 0 vendor, 1 renderer, 2 version
int glr_max_texture_size(void);
bool glr_can_cache(void);
// glr_program_load links the program from a binary saved earlier.
bool glr_program_load(uint32_t format, const void *data, int len);
// glr_program_compile compiles and links the program from source. On
// failure, log (of size cap) holds the error.
bool glr_program_compile(char *log, int cap);
// glr_program_binary copies the linked program's binary into buf, if it
// fits. It returns its length, 0 if there is none, or the negative
// length needed.
int glr_program_binary(uint32_t *format, void *buf, int cap);
const char *glr_vertex_source(void);
const char *glr_fragment_source(void);
void glr_setup(void);

uint32_t glr_texture(int w, int h, bool linear, const void *pix);
bool glr_texture_update(uint32_t tex, int x, int y, int w, int h, const void *pix);
uint32_t glr_framebuffer(uint32_t tex);
void glr_delete(uint32_t tex, uint32_t fbo);

void glr_target(uint32_t fbo, int w, int h);
void glr_clear(int x, int y, int w, int h, uint8_t r, uint8_t g, uint8_t b, uint8_t a);
void glr_draw(const glr_inst *in, int n, uint32_t tex, int blend);
int glr_error(void);

#endif

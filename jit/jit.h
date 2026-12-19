#pragma once
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif

// The registers of one guest thread, and why the last run stopped.
typedef struct {
    uint32_t r[16];
    uint32_t s[64];
    uint32_t cpsr, fpscr;
    uint32_t stop;  // one of STOP_...
    uint32_t arg;   // host function, bad address or exception number
    uint32_t pc;    // guest address of an exception
    uint64_t ticks; // instructions run, added up
} jit_state;

enum { STOP_TIME, STOP_HOST, STOP_MEMORY, STOP_EXCEPTION };

// The 4 GB a guest address can name; only the first `size` bytes exist, and
// the first page is left out so that null pointers are caught.
void* jit_memory(uint64_t size);

// One translator serves every guest thread: they run one at a time.
void jit_open(void* memory, uint32_t host_base, uint32_t call_return);
void jit_run(jit_state* s, uint64_t ticks);
#ifdef __cplusplus
}
#endif

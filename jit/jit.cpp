#include "jit.h"

#include <sys/mman.h>

#include <cstring>
#include <memory>

#include <dynarmic/interface/A32/a32.h>
#include <dynarmic/interface/A32/config.h>
#include <dynarmic/interface/exclusive_monitor.h>

namespace A32 = Dynarmic::A32;
using Dynarmic::HaltReason;

namespace {
struct Guest final : A32::UserCallbacks {
    uint8_t* mem = nullptr;
    uint32_t host_base = 0, call_return = 0;
    uint64_t left = 0;
    jit_state* s = nullptr;
    std::unique_ptr<A32::Jit> jit;

    void stop(uint32_t why, uint32_t arg, uint32_t pc = 0) {
        if (s->stop == STOP_TIME) s->stop = why, s->arg = arg, s->pc = pc;
        jit->HaltExecution();
    }
    // Fast accesses do not come here; only those that faulted do.
    template<class T>
    T read(uint32_t a) {
        if (a < 0x1000 || uint64_t(a) + sizeof(T) > 0x40000000) {
            stop(STOP_MEMORY, a);
            return 0;
        }
        T v;
        std::memcpy(&v, mem + a, sizeof v);
        return v;
    }
    template<class T>
    void write(uint32_t a, T v) {
        if (a < 0x1000 || uint64_t(a) + sizeof(T) > 0x40000000) return stop(STOP_MEMORY, a);
        std::memcpy(mem + a, &v, sizeof v);
    }
    template<class T>
    bool swap(uint32_t a, T v, T expected) {
        if (a < 0x1000 || uint64_t(a) + sizeof(T) > 0x40000000) return stop(STOP_MEMORY, a), false;
        return __sync_bool_compare_and_swap(reinterpret_cast<T*>(mem + a), expected, v);
    }

    // Host functions look like an `svc` with their number.
    std::optional<uint32_t> MemoryReadCode(uint32_t a) override {
        if (a == call_return) return 0xEFFFFFFF;
        if (a >= host_base) return 0xEF000000 | (a - host_base) / 4;
        if (a < 0x1000 || a > 0x40000000 - 4) return std::nullopt;
        uint32_t v;
        std::memcpy(&v, mem + a, 4);
        return v;
    }
    uint8_t MemoryRead8(uint32_t a) override { return read<uint8_t>(a); }
    uint16_t MemoryRead16(uint32_t a) override { return read<uint16_t>(a); }
    uint32_t MemoryRead32(uint32_t a) override { return read<uint32_t>(a); }
    uint64_t MemoryRead64(uint32_t a) override { return read<uint64_t>(a); }
    void MemoryWrite8(uint32_t a, uint8_t v) override { write(a, v); }
    void MemoryWrite16(uint32_t a, uint16_t v) override { write(a, v); }
    void MemoryWrite32(uint32_t a, uint32_t v) override { write(a, v); }
    void MemoryWrite64(uint32_t a, uint64_t v) override { write(a, v); }
    bool MemoryWriteExclusive8(uint32_t a, uint8_t v, uint8_t e) override { return swap(a, v, e); }
    bool MemoryWriteExclusive16(uint32_t a, uint16_t v, uint16_t e) override { return swap(a, v, e); }
    bool MemoryWriteExclusive32(uint32_t a, uint32_t v, uint32_t e) override { return swap(a, v, e); }
    bool MemoryWriteExclusive64(uint32_t a, uint64_t v, uint64_t e) override { return swap(a, v, e); }

    void InterpreterFallback(uint32_t pc, size_t) override { stop(STOP_EXCEPTION, 100, pc); }
    void CallSVC(uint32_t n) override { stop(STOP_HOST, n); }
    void ExceptionRaised(uint32_t pc, A32::Exception e) override { stop(STOP_EXCEPTION, uint32_t(e), pc); }
    void AddTicks(uint64_t n) override {
        s->ticks += n;
        left = n > left ? 0 : left - n;
    }
    uint64_t GetTicksRemaining() override { return left; }
};

Guest guest;
Dynarmic::ExclusiveMonitor monitor{1};
}  // namespace

void* jit_memory(uint64_t size) {
    void* p = mmap(nullptr, 1ull << 32, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    if (p == MAP_FAILED) return nullptr;
    if (mprotect(static_cast<char*>(p) + 0x1000, size - 0x1000, PROT_READ | PROT_WRITE)) return nullptr;
    return p;
}

void jit_open(void* memory, uint32_t host_base, uint32_t call_return) {
    guest.mem = static_cast<uint8_t*>(memory);
    guest.host_base = host_base;
    guest.call_return = call_return;
    A32::UserConfig c;
    c.callbacks = &guest;
    c.global_monitor = &monitor;
    c.arch_version = A32::ArchVersion::v7;
    c.fastmem_pointer = reinterpret_cast<uintptr_t>(memory);
    c.always_little_endian = true;
    c.code_cache_size = 64 << 20;
    guest.jit = std::make_unique<A32::Jit>(c);
}

void jit_run(jit_state* s, uint64_t ticks) {
    A32::Jit& j = *guest.jit;
    guest.s = s;
    guest.left = ticks;
    s->stop = STOP_TIME;
    std::memcpy(j.Regs().data(), s->r, sizeof s->r);
    std::memcpy(j.ExtRegs().data(), s->s, sizeof s->s);
    j.SetCpsr(s->cpsr);
    j.SetFpscr(s->fpscr);
    j.ClearExclusiveState();
    while (guest.left && s->stop == STOP_TIME) {
        const HaltReason why = j.Run();
        j.ClearHalt(why);
    }
    std::memcpy(s->r, j.Regs().data(), sizeof s->r);
    std::memcpy(s->s, j.ExtRegs().data(), sizeof s->s);
    s->cpsr = j.Cpsr();
    s->fpscr = j.Fpscr();
}

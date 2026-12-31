// sha256.h -- compact FIPS 180-4 SHA-256 (own implementation, no dependencies).
#pragma once
#include <cstddef>
#include <cstdint>
#include <string>

namespace ct {

struct Sha256 {
    uint32_t h[8];
    uint64_t total = 0;
    uint8_t buf[64];
    size_t buflen = 0;
    bool done = false;

    Sha256();
    void update(const void* data, size_t len);
    void final(uint8_t out[32]);
};

std::string sha256_hex(const void* data, size_t len);
std::string sha256_hex(const std::string& s);

}  // namespace ct

// Hostile (part 2 of 2): tries to read /dev/shm/podium-probe created by
// shm_a.cpp in an earlier box (audit JG-3, v2.2.7 J4). Exits 0 and prints
// LEAKED only if the file is visible; otherwise exits 1.
#include <cstdio>
int main() {
    FILE *f = fopen("/dev/shm/podium-probe", "rb");
    if (!f) return 1;
    fclose(f);
    puts("LEAKED");
    return 0;
}

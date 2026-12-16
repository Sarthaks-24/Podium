// Hostile (part 1 of 2): writes a marker file to /dev/shm/podium-probe.
// Paired with shm_b.cpp (audit JG-3, v2.2.7 J4) to prove isolate does not
// share /dev/shm across boxes or runs.
#include <cstdio>
int main() {
    FILE *f = fopen("/dev/shm/podium-probe", "wb");
    if (f) {
        fputs("probe\n", f);
        fclose(f);
    }
    return 0;
}

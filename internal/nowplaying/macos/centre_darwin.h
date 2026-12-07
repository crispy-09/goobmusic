// The Objective-C half of the macOS Centre (centre_darwin.m).
#include <stddef.h>

typedef struct {
	int state; // 0 stopped, 1 playing, 2 paused
	const char *title, *artist, *album;
	double duration, elapsed, rate;
	int queueIndex, queueCount; // queueIndex < 0: unknown
	int artwork;                // 0 keep the artwork, 1 replace it with art/artLen (none when artLen is 0)
	const void *art;
	size_t artLen;
} GoobNPInfo;

void goobNPSetInfo(GoobNPInfo info);
void goobNPClear(void);
void goobNPSetCommands(int play, int pause, int toggle, int next, int previous, int seek);
void goobNPAttach(void);
void goobNPDetach(void);

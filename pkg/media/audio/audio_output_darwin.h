#ifndef NODUNO_AUDIO_OUTPUT_DARWIN_H
#define NODUNO_AUDIO_OUTPUT_DARWIN_H

#include <stdint.h>

typedef struct NodunoPlaybackTap NodunoPlaybackTap;
int nodunoPlaybackAvailable(void);
NodunoPlaybackTap *nodunoStartPlayback(const char *uid, unsigned rate, int32_t *failure);
unsigned nodunoReadPlayback(NodunoPlaybackTap *tap, int16_t *out, unsigned samples);
void nodunoStopPlayback(NodunoPlaybackTap *tap);

#endif

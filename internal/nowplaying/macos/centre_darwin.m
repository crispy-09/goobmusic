// MPNowPlayingInfoCenter and MPRemoteCommandCenter for GoobMusic. Values are copied into Objective-C objects on the
// caller's thread (the Go memory is freed when the call returns); MediaPlayer is touched only on the main queue.
#import <AppKit/AppKit.h>
#import <MediaPlayer/MediaPlayer.h>
#include "centre_darwin.h"
#include "_cgo_export.h"

static MPMediaItemArtwork *goobArtwork; // main queue only
static NSMutableArray *goobTargets;     // {command, token} pairs, main queue only

static NSString *str(const char *s) { return s ? [NSString stringWithUTF8String:s] : @""; }

void goobNPSetInfo(GoobNPInfo in) {
	NSMutableDictionary *d = [NSMutableDictionary dictionary];
	d[MPMediaItemPropertyTitle] = str(in.title);
	d[MPMediaItemPropertyArtist] = str(in.artist);
	d[MPMediaItemPropertyAlbumTitle] = str(in.album);
	if (in.duration > 0) d[MPMediaItemPropertyPlaybackDuration] = @(in.duration);
	d[MPNowPlayingInfoPropertyElapsedPlaybackTime] = @(in.elapsed);
	d[MPNowPlayingInfoPropertyPlaybackRate] = @(in.rate);
	d[MPNowPlayingInfoPropertyDefaultPlaybackRate] = @1.0;
	d[MPNowPlayingInfoPropertyMediaType] = @(MPNowPlayingInfoMediaTypeAudio);
	if (in.queueIndex >= 0 && in.queueCount > 0) {
		d[MPNowPlayingInfoPropertyPlaybackQueueIndex] = @(in.queueIndex);
		d[MPNowPlayingInfoPropertyPlaybackQueueCount] = @(in.queueCount);
	}
	int replaceArt = in.artwork;
	NSImage *img = nil;
	if (replaceArt && in.artLen > 0) {
		img = [[NSImage alloc] initWithData:[NSData dataWithBytes:in.art length:in.artLen]];
	}
	MPNowPlayingPlaybackState state = in.state == 1 ? MPNowPlayingPlaybackStatePlaying
		: in.state == 2 ? MPNowPlayingPlaybackStatePaused : MPNowPlayingPlaybackStateStopped;
	dispatch_async(dispatch_get_main_queue(), ^{
		if (replaceArt) {
			goobArtwork = nil;
			if (img) {
				goobArtwork = [[MPMediaItemArtwork alloc] initWithBoundsSize:img.size
					requestHandler:^NSImage *(CGSize size) { return img; }];
			}
		}
		if (goobArtwork) d[MPMediaItemPropertyArtwork] = goobArtwork;
		MPNowPlayingInfoCenter *c = [MPNowPlayingInfoCenter defaultCenter];
		c.nowPlayingInfo = d;
		c.playbackState = state; // must be set on macOS: the sound comes from mpv, not AVFoundation
	});
}

void goobNPClear(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		goobArtwork = nil;
		MPNowPlayingInfoCenter *c = [MPNowPlayingInfoCenter defaultCenter];
		c.nowPlayingInfo = nil;
		c.playbackState = MPNowPlayingPlaybackStateStopped;
	});
}

void goobNPSetCommands(int play, int pause, int toggle, int next, int previous, int seek) {
	dispatch_async(dispatch_get_main_queue(), ^{
		MPRemoteCommandCenter *r = [MPRemoteCommandCenter sharedCommandCenter];
		r.playCommand.enabled = play;
		r.pauseCommand.enabled = pause;
		r.togglePlayPauseCommand.enabled = toggle;
		r.nextTrackCommand.enabled = next;
		r.previousTrackCommand.enabled = previous;
		r.changePlaybackPositionCommand.enabled = seek;
	});
}

// The commands GoobMusic doesn't offer: like and dislike (the app's Like has no dislike), stop, skipping by
// intervals, scanning, rate, shuffle and repeat, rating, bookmarks and languages.
static void disableOthers(MPRemoteCommandCenter *r) {
	for (MPRemoteCommand *c in @[r.stopCommand, r.skipForwardCommand, r.skipBackwardCommand, r.seekForwardCommand,
		r.seekBackwardCommand, r.changePlaybackRateCommand, r.changeRepeatModeCommand, r.changeShuffleModeCommand,
		r.ratingCommand, r.likeCommand, r.dislikeCommand, r.bookmarkCommand, r.enableLanguageOptionCommand,
		r.disableLanguageOptionCommand]) {
		c.enabled = NO;
	}
}

static void add(MPRemoteCommand *c, int cmd) {
	id token = [c addTargetWithHandler:^MPRemoteCommandHandlerStatus(MPRemoteCommandEvent *e) {
		double pos = 0;
		if ([e isKindOfClass:[MPChangePlaybackPositionCommandEvent class]]) {
			pos = ((MPChangePlaybackPositionCommandEvent *)e).positionTime;
		}
		return (MPRemoteCommandHandlerStatus)goobNPCommand(cmd, pos);
	}];
	[goobTargets addObject:@[c, token]];
}

void goobNPAttach(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (goobTargets) return;
		goobTargets = [NSMutableArray array];
		MPRemoteCommandCenter *r = [MPRemoteCommandCenter sharedCommandCenter];
		disableOthers(r);
		// the numbers are nowplaying.Command's
		add(r.playCommand, 0);
		add(r.pauseCommand, 1);
		add(r.togglePlayPauseCommand, 2);
		add(r.nextTrackCommand, 3);
		add(r.previousTrackCommand, 4);
		add(r.changePlaybackPositionCommand, 5);
	});
}

void goobNPDetach(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		for (NSArray *p in goobTargets) {
			MPRemoteCommand *c = p[0];
			[c removeTarget:p[1]];
			c.enabled = NO;
		}
		goobTargets = nil;
	});
}

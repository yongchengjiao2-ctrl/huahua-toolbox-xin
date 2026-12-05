namespace MeowToolbox;

internal static class FilmAudioProfile
{
    // VLC 3's default 6 ms overlap / 14 ms search produces audible seams on
    // low-pitched voices at faster rates. Keep the 30 ms stride, blend 15 ms,
    // and search 30 ms for a matching waveform before joining the next block.
    // audio-time-stretch inserts scaletempo itself; do not add it a second time
    // through audio-filter. At 1x the filter passes the original samples through.
    internal static string[] Options => new[] {
        "--audio-time-stretch",
        "--scaletempo-stride=30",
        "--scaletempo-overlap=0.5",
        "--scaletempo-search=30",
        // This Windows bundle otherwise chooses the nearest-neighbour "ugly"
        // resampler, adding audible images to 44.1 -> 48 kHz voices even at 1x.
        "--audio-resampler=speex",
        "--speex-resampler-quality=10"
    };
    internal static readonly float[] Rates = { .75f, 1f, 1.25f, 1.5f, 2f };
    internal static string[] PlayerOptions => new[] {
        "--no-video-title-show", "--vout=direct3d11", "--no-video-wallpaper",
        Options[0], Options[1], Options[2], Options[3], Options[4], Options[5]
    };
}

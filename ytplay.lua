-- mpv helpers loaded by ytplay.

-- Give each YouTube video in the queue its own thumbnail as cover art, which
-- macOS Now Playing shows as artwork. mqdefault exists for every video, maxresdefault does not.
mp.add_hook("on_load", 50, function()
    local id = mp.get_property("path", ""):match("[?&]v=([%w_-]+)")
    if id then
        mp.set_property_native("file-local-options/cover-art-files",
            { "https://i.ytimg.com/vi/" .. id .. "/mqdefault.jpg" })
    end
end)

-- yt-dlp needs a few seconds per song; say so instead of showing nothing. Skip the
-- playlist URL that only expands into the queue: mpv would leave its line on screen.
mp.register_event("start-file", function()
    if not mp.get_property("path", ""):find("list=") then
        mp.osd_message("\27[2m  Loading…\27[0m", 600)
    end
end)
mp.register_event("file-loaded", function() mp.osd_message("") end)

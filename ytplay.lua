-- mpv helper loaded by ytplay.

-- Give each YouTube video in the queue its own thumbnail as cover art, which
-- macOS Now Playing shows as artwork. mqdefault exists for every video, maxresdefault does not.
mp.add_hook("on_load", 50, function()
    local id = mp.get_property("path", ""):match("[?&]v=([%w_-]+)")
    if id then
        mp.set_property_native("file-local-options/cover-art-files",
            { "https://i.ytimg.com/vi/" .. id .. "/mqdefault.jpg" })
    end
end)

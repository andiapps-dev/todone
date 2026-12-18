<script lang="ts">
  // The few drawn icons the app uses where it used to use emoji and text glyphs (which look different on every
  // phone: the calendar emoji even shows "July 17"). All outline, one stroke weight, coloured by the text around them.
  const PATHS = {
    share: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2.5 21c.6-3.8 3.2-6 6.5-6s5.9 2.2 6.5 6M18 8v6M15 11h6',
    sort: 'M7 4v16M3.5 16.5L7 20l3.5-3.5M17 20V4M13.5 7.5L17 4l3.5 3.5',
    addmany: 'M4 6h12M4 11h12M4 16h7M18 14v7M14.5 17.5h7',
    import: 'M12 3v12M7.5 10.5L12 15l4.5-4.5M5 17v2a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-2',
    eye: 'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
    eyeoff: 'M4 4l16 16M9.5 5.8A9 9 0 0 1 12 5.5c6 0 9.5 6.5 9.5 6.5a17 17 0 0 1-2.800 3.500M6.500 7.500A16 16 0 0 0 2.500 12S6 18.500 12 18.500a9 9 0 0 0 4-.9M10 10a3 3 0 0 0 4 4',
    copytext: 'M9 4h6v3H9zM9 5.5H7a2 2 0 0 0-2 2V19a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V7.5a2 2 0 0 0-2-2h-2M9 12h6M9 16h6',
    activity: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3.5 2',
    rename: 'M4 20l1-4.5L15.5 5a2.1 2.1 0 0 1 3 0l.5.5a2.1 2.1 0 0 1 0 3L8.500 19 4 20zM13.500 7l3.500 3.500',
    palette: 'M12 3a9 9 0 1 0 0 18c1.5 0 2-.9 2-1.8 0-1.4-1.2-1.4-1.2-2.700 0-.9.700-1.500 1.700-1.500H17a4 4 0 0 0 4-4c0-4.400-4-8-9-8zM7.500 11h.01M10 7.500h.01M15 7.500h.01',
    archive: 'M3.500 5h17v4h-17zM5 9v9a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9M10 13h4',
    settings: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4v6M9 14v6',
    install: 'M8 3h8a1.5 1.5 0 0 1 1.5 1.5v15A1.5 1.5 0 0 1 16 21H8a1.5 1.5 0 0 1-1.5-1.5v-15A1.5 1.5 0 0 1 8 3zM12 7v6M9.5 10.5L12 13l2.5-2.5M12 17.5h.01',
    stats: 'M5 20v-9M12 20V5M19 20v-7',
    people: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2.5 21c.6-3.8 3.2-6 6.5-6s5.9 2.2 6.5 6M16 4.2a4 4 0 0 1 0 7.6M18 15c2 .7 3.2 2.7 3.5 6',
    signout: 'M10 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h4M15 8l4 4-4 4M19 12H9',
    export: 'M12 15V3M7.5 7.5L12 3l4.5 4.5M5 17v2a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-2',
    tag: 'M3.5 12V4.5h7.5l9 9-7.5 7.5zM7.5 8.5h.01',
    chevron: 'M6 9l6 6 6-6',
    group: 'M4 4.5h16v6H4zM4 13.5h16v6H4z',
    check: 'M5 12.5l4.5 4.5L19 7.5',
    x: 'M6 6l12 12M18 6L6 18',
    calendar: 'M6.5 5h11A3 3 0 0 1 20.5 8v9.5a3 3 0 0 1-3 3h-11a3 3 0 0 1-3-3V8a3 3 0 0 1 3-3zM3.5 10h17M8 3v4M16 3v4',
    star: 'M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1 5.9L12 16.9l-5.2 2.8 1-5.9-4.3-4.1 5.9-.8L12 3.5z',
    move: 'M4 8h14M14 4l4 4-4 4M20 16H6M10 12l-4 4 4 4',
    top: 'M5 4h14M12 20V9M6 14l6-6 6 6',
    keeptop: 'M5 3h14M5 7h14M12 21V11M7 16l5-5 5 5',
    pin: 'M9 4h6l-1 6 3 3v2H7v-2l3-3-1-6zM12 15v5',
    bottom: 'M5 20h14M12 4v11M6 10l6 6 6-6',
    trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6',
    checksquare: 'M7 4h10a3 3 0 0 1 3 3v10a3 3 0 0 1-3 3H7a3 3 0 0 1-3-3V7a3 3 0 0 1 3-3zM8.5 12l2.5 2.5 4.5-5',
    copy: 'M10 8h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2zM16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2',
    indent: 'M5 6h14M5 18h14M11 12h8M5 9l3 3-3 3',
    info: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 11v5.5M12 7.8h.01',
    bell: 'M6 16v-5a6 6 0 0 1 12 0v5l2 2H4zM10 21h4',
    undo: 'M9 14L4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3',
    sun: 'M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4',
    search: 'M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM20 20l-4-4',
    sparkle: 'M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8L12 3zM19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8L19 16z',
    home: 'M4 11l8-7 8 7M6 9.5V19a1 1 0 0 0 1 1h3.5v-5h3v5H17a1 1 0 0 0 1-1V9.5',
  } as const;

  type IconName = keyof typeof PATHS;
  let { name, size = 20 }: { name: IconName; size?: number } = $props();
</script>

<svg class="icon" viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d={PATHS[name]} /></svg>

// Up to 0.4.4, aircue was called airswipe. Settings with the old name still work, such as AIRSWIPE_MASTER; the new name
// wins. main.ts imports this first, as other files read the settings when they load.
for (const [name, value] of Object.entries(process.env))
  if (name.startsWith("AIRSWIPE_")) process.env["AIRCUE_" + name.slice("AIRSWIPE_".length)] ??= value;

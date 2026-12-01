# Profile Photos

AI-generated portraits of fictional people for development seed data and tests.
There are 13 female (`female/`) and 13 male (`male/`) portraits, 512 × 512 JPEG.
Number 13 in each folder is used for the bootstrap users alice and bob.
They are under CC0-1.0 (see `REUSE.toml`).

Use these photos when you need faces. Do not download portraits from external
services for seed data.

## How They Were Made

The model was ByteDance Seedream 5 Pro, through ElevenLabs. Each prompt made
two portraits, which were cropped to a centred square and resized:

> Head-and-shoulders profile photo of a {person}, {expression}, looking at the
> camera. Candid casual portrait for a chat app avatar, softly blurred {setting}
> background, {light}, realistic skin texture, 50mm lens. Square crop, face
> centred.

| Files            | Person                                                  |
| ---------------- | ------------------------------------------------------- |
| `female/01`–`02` | Black woman, late 20s, natural curly hair               |
| `female/03`–`04` | East Asian woman, early 30s, bob haircut, round glasses |
| `female/05`–`06` | South Asian woman, mid 30s, long dark hair              |
| `female/07`–`08` | White European woman, late 50s, short grey hair         |
| `female/09`–`10` | Latina woman, early 40s, wavy brown hair                |
| `female/11`–`12` | White woman, early 20s, freckles, red hair              |
| `male/01`–`02`   | Black man, early 30s, short beard                       |
| `male/03`–`04`   | East Asian man, late 20s, tousled hair, hoodie          |
| `male/05`–`06`   | South Asian man, early 40s, trimmed beard, glasses      |
| `male/07`–`08`   | White European man, early 60s, grey hair and stubble    |
| `male/09`–`10`   | Middle Eastern man, mid 30s, short hair, light beard    |
| `male/11`–`12`   | Latino man, early 20s, curly dark hair                  |

To add photos, keep the same prompt style and file format, and use the next
free number in the folder.

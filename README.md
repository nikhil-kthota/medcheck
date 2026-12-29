# medcheck

Type the name on a medicine box and see what's in it and why it's used. It covers brands from India, the US, Canada and Europe, about 285,000 entries in total.

**Try it: [whatisthismedicine.vercel.app](https://whatisthismedicine.vercel.app)**

The server sleeps when nobody is using it, so the first search can take a few seconds.

![Becosules open at the help desk](docs/screenshot.jpg)

You can also add a few medicines to a strip and check them against each other. The app looks for each pair in the official US drug labels and shows you the passage it found. If there is no label to read, it says so.

**This is a personal project, not medical advice.** No doctor or pharmacist has reviewed it, and it can miss things. Ask one before you start, stop or change a medicine.

## Running it

You need Go 1.27 and Node (I use 24). The commands below are for Windows.

```
cd web
npm install
npm run build

cd ../server
go build -o medcheck.exe .
./medcheck.exe serve
```

Then open http://localhost:8090. Start the server from the `server` folder, because it looks for the built page and its cache relative to there.

Searching works offline. Opening a medicine usually needs the internet the first time, and the result is then cached in `server/.cache`.

### Asking questions

The question box ("Can I drink alcohol?") finds the closest passages in the labels using a small embedding model that runs on your own machine. It quotes the labels and doesn't write answers. It needs [Ollama](https://ollama.com):

```
ollama pull embeddinggemma
```

Everything else works without it.

### Working on the front end

Build the server first, then run these in two terminals:

```
cd web
npm run api
```

```
cd web
npm run dev
```

The dev page is at http://localhost:5173. `npm run api` only works on Windows. Elsewhere, start the server by hand.

## How it's put together

`server` is Go with no dependencies outside the standard library. The medicine list is compiled into the program, so there's no database. `web` is Vue 3 with Redux Toolkit. `redux.ts` is the few lines that connect the two.

## Where the data comes from

| What | Source |
| --- | --- |
| Indian brands | [Indian Medicine Dataset](https://github.com/junioralive/Indian-Medicine-Dataset), an unofficial list copied from a pharmacy site ([MIT licence](server/engine/data/LICENSE-indian-medicine-dataset.txt)) |
| US names | RxNorm |
| Canadian brands | Health Canada's Drug Product Database |
| European brands | European Medicines Agency |
| Why it's used | Mostly MedlinePlus, then US labels and the EMA. Some are short summaries with a link to the source |
| Pair checks and questions | US labels from openFDA and DailyMed |

The Indian list only keeps the first two ingredients of a medicine. About 200 of the common ones have been filled in, along with 41 products it was missing, from makers' sites where possible and pharmacy pages where not. About 26,200 are still cut short, and the app marks them.

Pair checks lean on US labels, so medicines that aren't sold in the US are covered less well.

## Tests

```
cd server
go test ./...
./medcheck.exe eval

cd ../web
npm test
```

`eval` runs 84 medicine pairs and 38 questions with known answers. It needs the internet and Ollama, and the first run is slow.

You can also look things up from the terminal:

```
./medcheck.exe find "Zerodol SP"
./medcheck.exe check "Dolo 650" Combiflam
./medcheck.exe ask "Can I drink alcohol?" metformin
```

## Licence

The code is under the [MIT licence](LICENSE). The medicine data belongs to the sources listed above.

export default function HarborScene() {
    return (
        <svg
            aria-hidden="true"
            className="pointer-events-none absolute right-0 bottom-0 hidden h-full w-[55%] sm:block"
            preserveAspectRatio="xMaxYMax slice"
            viewBox="0 0 640 174"
        >
            <defs>
                <linearGradient id="fade">
                    <stop stopColor="white" stopOpacity="0" />
                    <stop offset=".43" stopColor="white" />
                </linearGradient>
                <mask id="horizon">
                    <path fill="url(#fade)" d="M0 0h640v174H0z" />
                </mask>
            </defs>
            <g mask="url(#horizon)">
                <circle cx="495" cy="93" r="67" fill="#cfe4ff" />
                <path
                    fill="#fff"
                    opacity=".8"
                    d="M230 61h130q-6-10-25-10-18-27-48 1-42-5-57 9M529 44h107q-4-10-30-10-26-21-46 2-22-2-31 8"
                />
                <path fill="#c1d9fa" d="M0 138 185 115 252 128 324 110 390 121 454 104 540 127 640 92V174H0" />
                <path fill="#97c4f6" d="M0 132h640v42H0z" />
                <path fill="#518bd5" d="m384 151 42-16 23-19 71-5 40 14 29-8 51 9v48H380z" />
                <path fill="#225498" d="m419 143 44-17 58 2 32 10 54-12 33 11v37H360z" />
                <path fill="#fff" d="m470 120 8-61h24l8 61z" />
                <path fill="#4a8ee7" d="m470 120 2-16h36l2 16zm5-36 2-14h26l2 14z" />
                <path fill="#174377" opacity=".18" d="M491 60h11l8 60h-13z" />
                <path fill="#123966" d="M473 56h34v6h-34zm4-14 13-11 13 11zm10 70h6v8h-6zm1-21h4v6h-4z" />
                <path fill="#ffca68" stroke="#15447b" strokeWidth="3" d="M481 43h18v13h-18z" />
                <path
                    d="M490 31v-6m0 18v12M375 55q6-2 12 6 3-8 11-9m-45 26q6-1 10 5 4-6 10-7m196-5q6-1 10 5 4-6 10-7"
                    fill="none"
                    stroke="#255992"
                    strokeWidth="2.4"
                    strokeLinecap="round"
                />
                <path fill="#16447e" d="M529 121l9-33 10 33zm-96 2 6-25 7 25zm147 4 12-45 12 45z" />
                <path fill="#fff" d="m302 134 27-43v43zm31 0v-32l16 32z" />
                <path fill="#215a9f" d="M298 137h57l-9 7h-40z" />
                <path fill="#73acef" d="M0 154q190-11 305-3t335 4v30H0z" />
                <path
                    d="M263 146h31m54-1h43m-93 17h53m-115-28h41m128 29h100m58-3h57"
                    stroke="#d7ecff"
                    strokeWidth="3"
                    strokeLinecap="round"
                />
            </g>
        </svg>
    );
}

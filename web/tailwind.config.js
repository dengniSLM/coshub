/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        canvas: {
          DEFAULT: '#09090b',
          elevated: '#121216',
          card: '#18181d',
          border: '#27272f',
        },
        accent: {
          DEFAULT: '#f43f5e',
          hover: '#fb7185',
        },
      },
    },
  },
  plugins: [],
}

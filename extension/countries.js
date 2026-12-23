// Usual hours to start from, by country: hours for each day from Monday, whether
// Friday has lunch, and lunch in minutes. They are common full-time hours, not
// legal advice; contracts and collective agreements differ.
const fiveDays = (hours) => [hours, hours, hours, hours, hours, 0, 0];
const USUAL_HOURS = {
  AT: { hours: [8.25, 8.25, 8.25, 8.25, 5.5, 0, 0], lunch: 30, noLunchOnFriday: true },
  AU: { hours: fiveDays(7.6), lunch: 30 },
  CA: { hours: fiveDays(8), lunch: 30 },
  CH: { hours: fiveDays(8.4), lunch: 30 },
  DE: { hours: fiveDays(8), lunch: 30 },
  ES: { hours: fiveDays(8), lunch: 60 },
  FR: { hours: fiveDays(7), lunch: 60 },
  GB: { hours: fiveDays(7.5), lunch: 30 },
  IE: { hours: fiveDays(7.8), lunch: 30 },
  IN: { hours: [8, 8, 8, 8, 8, 8, 0], lunch: 30 },
  IT: { hours: fiveDays(8), lunch: 60 },
  JP: { hours: fiveDays(8), lunch: 60 },
  NL: { hours: fiveDays(8), lunch: 30 },
  US: { hours: fiveDays(8), lunch: 30 },
};

// The first day of the week and the free days, with Monday as 1 and Sunday as 7,
// as the browser knows them for a country.
function weekIn(country) {
  const locale = new Intl.Locale('en', { region: country });
  return locale.getWeekInfo?.() ?? locale.weekInfo ?? { firstDay: 1, weekend: [6, 7] };
}

// Elsewhere 8 hours on every work day are only a start.
const usualHours = (country) => USUAL_HOURS[country]
  ?? { hours: [1, 2, 3, 4, 5, 6, 7].map((day) => (weekIn(country).weekend.includes(day) ? 0 : 8)), lunch: 30 };

const usesHours12 = (country) => Boolean(new Intl.DateTimeFormat(`en-${country}`, { hour: 'numeric' }).resolvedOptions().hour12);

// The country of the computer's time zone, or of the browser's language if the
// zone has several.
function guessCountry(countries) {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const matches = countries.filter(({ code }) => {
    const locale = new Intl.Locale('en', { region: code });
    return (locale.getTimeZones?.() ?? locale.timeZones ?? []).includes(zone);
  }).map(({ code }) => code);
  const spoken = navigator.languages.map((language) => new Intl.Locale(language).region).filter(Boolean);
  return spoken.find((code) => matches.includes(code)) ?? matches[0] ?? '';
}

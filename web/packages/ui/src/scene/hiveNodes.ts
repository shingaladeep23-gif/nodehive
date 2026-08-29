// Metro coordinates used to place the hive's node marks on the world map.
//
// HONESTY NOTE, and it matters because the brand is built on it: these are real
// city coordinates, not real host locations. NodeHive has no deployed fleet to
// plot yet. The map is illustrative geography ("consumer GPUs live in cities,
// and cities take turns being asleep"), and the surface that renders it says so
// in visible copy. Do not relabel this as live fleet data, and do not wire it to
// a host count, until there is a real endpoint behind it.
//
// Chosen for metros with large consumer-GPU populations, spread across enough
// longitudes that the day/night terminator always crosses some of them. Rajkot
// and Pune are deliberate: they are the two cities in the landing page's story.

export interface HiveNode {
  /** Degrees east, -180..180. */
  lon: number;
  /** Degrees north, -90..90. */
  lat: number;
}

export const HIVE_NODES: readonly HiveNode[] = [
  // South Asia (Rajkot and Pune are the story's two rooms).
  { lon: 70.8, lat: 22.3 }, // Rajkot
  { lon: 73.9, lat: 18.5 }, // Pune
  { lon: 72.9, lat: 19.1 }, // Mumbai
  { lon: 77.2, lat: 28.6 }, // Delhi
  { lon: 77.6, lat: 13.0 }, // Bengaluru
  { lon: 78.5, lat: 17.4 }, // Hyderabad
  { lon: 80.3, lat: 13.1 }, // Chennai
  { lon: 88.4, lat: 22.6 }, // Kolkata
  { lon: 72.6, lat: 23.0 }, // Ahmedabad
  { lon: 75.8, lat: 26.9 }, // Jaipur
  { lon: 67.0, lat: 24.9 }, // Karachi
  { lon: 90.4, lat: 23.8 }, // Dhaka

  // East and Southeast Asia.
  { lon: 103.8, lat: 1.4 }, // Singapore
  { lon: 106.8, lat: -6.2 }, // Jakarta
  { lon: 121.0, lat: 14.6 }, // Manila
  { lon: 100.5, lat: 13.8 }, // Bangkok
  { lon: 106.7, lat: 10.8 }, // Ho Chi Minh City
  { lon: 101.7, lat: 3.1 }, // Kuala Lumpur
  { lon: 114.2, lat: 22.3 }, // Hong Kong
  { lon: 121.5, lat: 31.2 }, // Shanghai
  { lon: 116.4, lat: 39.9 }, // Beijing
  { lon: 114.1, lat: 22.5 }, // Shenzhen
  { lon: 127.0, lat: 37.6 }, // Seoul
  { lon: 139.7, lat: 35.7 }, // Tokyo
  { lon: 135.5, lat: 34.7 }, // Osaka
  { lon: 121.6, lat: 25.0 }, // Taipei

  // Oceania.
  { lon: 151.2, lat: -33.9 }, // Sydney
  { lon: 145.0, lat: -37.8 }, // Melbourne
  { lon: 174.8, lat: -36.9 }, // Auckland

  // Middle East and Africa.
  { lon: 55.3, lat: 25.2 }, // Dubai
  { lon: 29.0, lat: 41.0 }, // Istanbul
  { lon: 34.8, lat: 32.1 }, // Tel Aviv
  { lon: 31.2, lat: 30.0 }, // Cairo
  { lon: 3.4, lat: 6.5 }, // Lagos
  { lon: 36.8, lat: -1.3 }, // Nairobi
  { lon: 28.0, lat: -26.2 }, // Johannesburg

  // Europe.
  { lon: 37.6, lat: 55.8 }, // Moscow
  { lon: 21.0, lat: 52.2 }, // Warsaw
  { lon: 13.4, lat: 52.5 }, // Berlin
  { lon: 4.9, lat: 52.4 }, // Amsterdam
  { lon: -0.1, lat: 51.5 }, // London
  { lon: 2.4, lat: 48.9 }, // Paris
  { lon: -3.7, lat: 40.4 }, // Madrid
  { lon: 9.2, lat: 45.5 }, // Milan
  { lon: 18.1, lat: 59.3 }, // Stockholm
  { lon: 30.5, lat: 50.5 }, // Kyiv

  // South and Central America.
  { lon: -46.6, lat: -23.6 }, // Sao Paulo
  { lon: -43.2, lat: -22.9 }, // Rio de Janeiro
  { lon: -58.4, lat: -34.6 }, // Buenos Aires
  { lon: -70.7, lat: -33.5 }, // Santiago
  { lon: -74.1, lat: 4.7 }, // Bogota
  { lon: -77.0, lat: -12.1 }, // Lima
  { lon: -99.1, lat: 19.4 }, // Mexico City
  { lon: -103.3, lat: 20.7 }, // Guadalajara

  // North America.
  { lon: -118.3, lat: 34.1 }, // Los Angeles
  { lon: -122.4, lat: 37.8 }, // San Francisco
  { lon: -122.3, lat: 47.6 }, // Seattle
  { lon: -105.0, lat: 39.7 }, // Denver
  { lon: -97.7, lat: 30.3 }, // Austin
  { lon: -96.8, lat: 32.8 }, // Dallas
  { lon: -87.6, lat: 41.9 }, // Chicago
  { lon: -79.4, lat: 43.7 }, // Toronto
  { lon: -73.6, lat: 45.5 }, // Montreal
  { lon: -74.0, lat: 40.7 }, // New York
  { lon: -84.4, lat: 33.8 }, // Atlanta
  { lon: -80.2, lat: 25.8 }, // Miami
  { lon: -123.1, lat: 49.3 }, // Vancouver
];

/**
 * Unit direction of the subsolar point (the spot the sun is directly over) at
 * `date`, in the same coordinate convention `hiveMap` uses for its sphere:
 * x = cos(lat)cos(lon), y = sin(lat), z = cos(lat)sin(lon).
 *
 * Declination uses the standard low-precision formula (within ~0.5 degrees,
 * far better than this needs) and the subsolar longitude comes straight from
 * UTC: the sun is over lon 0 at 12:00 UTC and moves 15 degrees west per hour.
 * The point is that the lit side of the map is *genuinely* the side of Earth
 * where it is night right now, rather than a decorative sweep.
 */
export function subsolarDirection(date: Date = new Date()): [number, number, number] {
  const startOfYear = Date.UTC(date.getUTCFullYear(), 0, 1);
  const dayOfYear = Math.floor((date.getTime() - startOfYear) / 86400000) + 1;
  const declDeg = 23.44 * Math.sin((2 * Math.PI * (dayOfYear - 81)) / 365);

  const utcHours =
    date.getUTCHours() +
    date.getUTCMinutes() / 60 +
    date.getUTCSeconds() / 3600;
  let lonDeg = 180 - 15 * utcHours;
  while (lonDeg > 180) lonDeg -= 360;
  while (lonDeg < -180) lonDeg += 360;

  const lat = (declDeg * Math.PI) / 180;
  const lon = (lonDeg * Math.PI) / 180;
  return [
    Math.cos(lat) * Math.cos(lon),
    Math.sin(lat),
    Math.cos(lat) * Math.sin(lon),
  ];
}

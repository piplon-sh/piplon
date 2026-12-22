// Places the hub can put on the map. Written for this project from
// well-known geographic coordinates (public facts), rounded to 0.1 degree:
// no third-party dataset is copied. See hub/README.md.
//
// CITIES: "CC|Name|lat|lon|alias;alias", one per line.
// COUNTRIES: "CC|lat|lon", an approximate centre, used when the city is not listed.

export const CITIES = `
AE|Dubai|25.2|55.3
AE|Abu Dhabi|24.5|54.4
AF|Kabul|34.5|69.2
AL|Tirana|41.3|19.8
AM|Yerevan|40.2|44.5
AO|Luanda|-8.8|13.2
AR|Buenos Aires|-34.6|-58.4
AR|Córdoba|-31.4|-64.2|Cordoba
AR|Rosario|-32.9|-60.7
AR|Mendoza|-32.9|-68.8
AT|Vienna|48.2|16.4|Wien
AT|Graz|47.1|15.4
AT|Salzburg|47.8|13.0
AT|Innsbruck|47.3|11.4
AT|Linz|48.3|14.3
AU|Sydney|-33.9|151.2
AU|Melbourne|-37.8|145.0
AU|Brisbane|-27.5|153.0
AU|Perth|-31.95|115.9
AU|Adelaide|-34.9|138.6
AU|Canberra|-35.3|149.1
AU|Hobart|-42.9|147.3
AZ|Baku|40.4|49.9
BA|Sarajevo|43.9|18.4
BD|Dhaka|23.8|90.4
BD|Chittagong|22.3|91.8
BE|Brussels|50.85|4.35|Bruxelles;Brussel
BE|Antwerp|51.2|4.4|Antwerpen
BE|Ghent|51.05|3.7|Gent
BE|Liège|50.6|5.6|Liege
BG|Sofia|42.7|23.3
BH|Manama|26.2|50.6
BO|La Paz|-16.5|-68.1
BO|Santa Cruz|-17.8|-63.2
BR|São Paulo|-23.55|-46.6|Sao Paulo
BR|Rio de Janeiro|-22.9|-43.2
BR|Brasília|-15.8|-47.9|Brasilia
BR|Belo Horizonte|-19.9|-43.9
BR|Porto Alegre|-30.0|-51.2
BR|Curitiba|-25.4|-49.3
BR|Recife|-8.05|-34.9
BR|Fortaleza|-3.7|-38.5
BR|Salvador|-13.0|-38.5
BR|Manaus|-3.1|-60.0
BR|Florianópolis|-27.6|-48.5|Florianopolis
BY|Minsk|53.9|27.6
CA|Toronto|43.65|-79.4
CA|Montreal|45.5|-73.6|Montréal
CA|Vancouver|49.3|-123.1
CA|Calgary|51.05|-114.1
CA|Edmonton|53.5|-113.5
CA|Ottawa|45.4|-75.7
CA|Winnipeg|49.9|-97.1
CA|Quebec City|46.8|-71.2|Québec;Quebec
CA|Halifax|44.65|-63.6
CA|Victoria|48.4|-123.4
CH|Zurich|47.4|8.5|Zürich
CH|Geneva|46.2|6.1|Genève;Geneve
CH|Basel|47.6|7.6
CH|Bern|46.95|7.45
CH|Lausanne|46.5|6.6
CL|Santiago|-33.45|-70.7
CL|Valparaíso|-33.05|-71.6|Valparaiso
CN|Beijing|39.9|116.4
CN|Shanghai|31.2|121.5
CN|Shenzhen|22.5|114.1
CN|Guangzhou|23.1|113.3
CN|Hangzhou|30.25|120.2
CN|Chengdu|30.7|104.1
CN|Wuhan|30.6|114.3
CN|Nanjing|32.05|118.8
CN|Xi'an|34.3|108.9|Xian
CN|Chongqing|29.6|106.5
CN|Tianjin|39.1|117.2
CN|Suzhou|31.3|120.6
CO|Bogotá|4.7|-74.1|Bogota
CO|Medellín|6.25|-75.6|Medellin
CO|Cali|3.45|-76.5
CR|San José|9.9|-84.1|San Jose
CU|Havana|23.1|-82.4|La Habana
CY|Nicosia|35.2|33.4
CY|Limassol|34.7|33.0
CZ|Prague|50.1|14.4|Praha
CZ|Brno|49.2|16.6
DE|Berlin|52.5|13.4
DE|Hamburg|53.55|10.0
DE|Munich|48.1|11.6|München;Muenchen
DE|Cologne|50.9|6.95|Köln;Koeln
DE|Frankfurt|50.1|8.7|Frankfurt am Main
DE|Stuttgart|48.8|9.2
DE|Düsseldorf|51.2|6.8|Dusseldorf;Duesseldorf
DE|Leipzig|51.3|12.4
DE|Dresden|51.05|13.7
DE|Nuremberg|49.45|11.1|Nürnberg;Nuernberg
DE|Hanover|52.4|9.7|Hannover
DE|Bremen|53.1|8.8
DE|Essen|51.45|7.0
DE|Dortmund|51.5|7.5
DE|Karlsruhe|49.0|8.4
DE|Bonn|50.7|7.1
DE|Falkenstein|50.5|12.4
DE|Fürth|49.5|11.0|Fuerth
DE|Mannheim|49.5|8.5
DE|Freiburg|48.0|7.85
DE|Kiel|54.3|10.1
DK|Copenhagen|55.7|12.6|København;Kobenhavn
DK|Aarhus|56.15|10.2
DZ|Algiers|36.75|3.05
EC|Quito|-0.2|-78.5
EC|Guayaquil|-2.2|-79.9
EE|Tallinn|59.4|24.75
EG|Cairo|30.05|31.25
EG|Alexandria|31.2|29.9
ES|Madrid|40.4|-3.7
ES|Barcelona|41.4|2.2
ES|Valencia|39.5|-0.4
ES|Seville|37.4|-6.0|Sevilla
ES|Bilbao|43.25|-2.9
ES|Málaga|36.7|-4.4|Malaga
ES|Zaragoza|41.65|-0.9
ES|Palma|39.6|2.65
ET|Addis Ababa|9.0|38.75
FI|Helsinki|60.2|24.9
FI|Tampere|61.5|23.8
FI|Espoo|60.2|24.65
FR|Paris|48.9|2.35
FR|Marseille|43.3|5.4
FR|Lyon|45.75|4.85
FR|Toulouse|43.6|1.45
FR|Nice|43.7|7.25
FR|Nantes|47.2|-1.55
FR|Strasbourg|48.6|7.75
FR|Montpellier|43.6|3.9
FR|Bordeaux|44.85|-0.6
FR|Lille|50.6|3.05
FR|Rennes|48.1|-1.7
FR|Grenoble|45.2|5.7
FR|Roubaix|50.7|3.2
FR|Gravelines|51.0|2.1
GB|London|51.5|-0.1
GB|Manchester|53.5|-2.25
GB|Birmingham|52.5|-1.9
GB|Edinburgh|55.95|-3.2
GB|Glasgow|55.85|-4.25
GB|Leeds|53.8|-1.55
GB|Bristol|51.45|-2.6
GB|Cambridge|52.2|0.1
GB|Oxford|51.75|-1.25
GB|Liverpool|53.4|-3.0
GB|Cardiff|51.5|-3.2
GB|Belfast|54.6|-5.9
GB|Newcastle|54.95|-1.6
GE|Tbilisi|41.7|44.8
GH|Accra|5.6|-0.2
GR|Athens|37.95|23.7|Athina
GR|Thessaloniki|40.65|22.9
GT|Guatemala City|14.6|-90.5
HK|Hong Kong|22.3|114.2
HR|Zagreb|45.8|16.0
HR|Split|43.5|16.45
HU|Budapest|47.5|19.05
ID|Jakarta|-6.2|106.8
ID|Surabaya|-7.25|112.75
ID|Bandung|-6.9|107.6
ID|Denpasar|-8.65|115.2|Bali
IE|Dublin|53.35|-6.25
IE|Cork|51.9|-8.5
IL|Tel Aviv|32.1|34.8
IL|Jerusalem|31.8|35.2
IL|Haifa|32.8|35.0
IN|Mumbai|19.1|72.9|Bombay
IN|Delhi|28.6|77.2|New Delhi
IN|Bangalore|12.95|77.6|Bengaluru
IN|Hyderabad|17.4|78.5
IN|Chennai|13.1|80.3|Madras
IN|Kolkata|22.6|88.4|Calcutta
IN|Pune|18.5|73.85
IN|Ahmedabad|23.0|72.6
IN|Jaipur|26.9|75.8
IN|Noida|28.55|77.4
IN|Gurgaon|28.45|77.0|Gurugram
IQ|Baghdad|33.3|44.4
IR|Tehran|35.7|51.4
IS|Reykjavik|64.15|-21.9|Reykjavík
IT|Rome|41.9|12.5|Roma
IT|Milan|45.45|9.2|Milano
IT|Naples|40.85|14.25|Napoli
IT|Turin|45.05|7.7|Torino
IT|Florence|43.8|11.25|Firenze
IT|Bologna|44.5|11.35
IT|Venice|45.45|12.3|Venezia
IT|Palermo|38.1|13.35
IT|Genoa|44.4|8.95|Genova
JM|Kingston|18.0|-76.8
JO|Amman|31.95|35.9
JP|Tokyo|35.7|139.7
JP|Osaka|34.7|135.5
JP|Yokohama|35.45|139.6
JP|Nagoya|35.2|136.9
JP|Sapporo|43.05|141.35
JP|Fukuoka|33.6|130.4
JP|Kyoto|35.0|135.8
JP|Kobe|34.7|135.2
JP|Sendai|38.25|140.9
JP|Hiroshima|34.4|132.45
KE|Nairobi|-1.3|36.8
KE|Mombasa|-4.05|39.65
KG|Bishkek|42.9|74.6
KH|Phnom Penh|11.55|104.9
KR|Seoul|37.55|127.0
KR|Busan|35.2|129.05
KR|Incheon|37.45|126.7
KW|Kuwait City|29.4|48.0
KZ|Almaty|43.25|76.9
KZ|Astana|51.15|71.45
LB|Beirut|33.9|35.5
LK|Colombo|6.9|79.85
LT|Vilnius|54.7|25.3
LT|Kaunas|54.9|23.9
LU|Luxembourg|49.6|6.1
LV|Riga|56.95|24.1
MA|Casablanca|33.6|-7.6
MA|Rabat|34.0|-6.85
MA|Marrakesh|31.6|-8.0|Marrakech
MD|Chișinău|47.0|28.85|Chisinau
ME|Podgorica|42.45|19.25
MK|Skopje|42.0|21.45
MM|Yangon|16.85|96.15
MN|Ulaanbaatar|47.9|106.9
MO|Macau|22.2|113.55|Macao
MT|Valletta|35.9|14.5
MU|Port Louis|-20.15|57.5
MX|Mexico City|19.4|-99.1|Ciudad de México;Ciudad de Mexico
MX|Guadalajara|20.65|-103.35
MX|Monterrey|25.7|-100.3
MX|Puebla|19.05|-98.2
MX|Tijuana|32.5|-117.0
MX|Querétaro|20.6|-100.4|Queretaro
MX|Cancún|21.15|-86.85|Cancun
MY|Kuala Lumpur|3.15|101.7
MY|Penang|5.4|100.3|George Town
MY|Johor Bahru|1.5|103.75
NG|Lagos|6.5|3.4
NG|Abuja|9.05|7.5
NL|Amsterdam|52.4|4.9
NL|Rotterdam|51.9|4.5
NL|The Hague|52.1|4.3|Den Haag
NL|Utrecht|52.1|5.1
NL|Eindhoven|51.45|5.5
NL|Groningen|53.2|6.55
NO|Oslo|59.9|10.75
NO|Bergen|60.4|5.3
NO|Trondheim|63.4|10.4
NP|Kathmandu|27.7|85.3
NZ|Auckland|-36.85|174.75
NZ|Wellington|-41.3|174.8
NZ|Christchurch|-43.5|172.6
OM|Muscat|23.6|58.4
PA|Panama City|9.0|-79.5|Panamá
PE|Lima|-12.05|-77.05
PH|Manila|14.6|121.0
PH|Cebu|10.3|123.9
PH|Davao|7.1|125.6
PK|Karachi|24.85|67.0
PK|Lahore|31.55|74.35
PK|Islamabad|33.7|73.05
PL|Warsaw|52.25|21.0|Warszawa
PL|Kraków|50.05|19.95|Krakow;Cracow
PL|Wrocław|51.1|17.05|Wroclaw
PL|Gdańsk|54.35|18.65|Gdansk
PL|Poznań|52.4|16.9|Poznan
PL|Łódź|51.75|19.45|Lodz
PR|San Juan|18.45|-66.1
PT|Lisbon|38.7|-9.15|Lisboa
PT|Porto|41.15|-8.6
PY|Asunción|-25.3|-57.6|Asuncion
QA|Doha|25.3|51.5
RO|Bucharest|44.45|26.1|București;Bucuresti
RO|Cluj-Napoca|46.75|23.6|Cluj
RO|Timișoara|45.75|21.2|Timisoara
RS|Belgrade|44.8|20.45|Beograd
RS|Novi Sad|45.25|19.85
RU|Moscow|55.75|37.6|Moskva
RU|Saint Petersburg|59.95|30.3|St Petersburg;St. Petersburg
RU|Novosibirsk|55.0|82.9
RU|Yekaterinburg|56.85|60.6
RU|Kazan|55.8|49.1
RU|Vladivostok|43.1|131.9
SA|Riyadh|24.7|46.7
SA|Jeddah|21.5|39.2
SE|Stockholm|59.3|18.05
SE|Gothenburg|57.7|12.0|Göteborg;Goteborg
SE|Malmö|55.6|13.0|Malmo
SE|Uppsala|59.85|17.65
SG|Singapore|1.35|103.8
SI|Ljubljana|46.05|14.5
SK|Bratislava|48.15|17.1
SK|Košice|48.7|21.25|Kosice
SN|Dakar|14.7|-17.45
TH|Bangkok|13.75|100.5
TH|Chiang Mai|18.8|99.0
TN|Tunis|36.8|10.2
TR|Istanbul|41.0|29.0|İstanbul
TR|Ankara|39.95|32.85
TR|Izmir|38.4|27.15|İzmir
TW|Taipei|25.05|121.55
TW|Kaohsiung|22.6|120.3
TW|Taichung|24.15|120.7
TZ|Dar es Salaam|-6.8|39.3
UA|Kyiv|50.45|30.5|Kiev
UA|Lviv|49.85|24.0
UA|Kharkiv|50.0|36.25
UA|Odesa|46.5|30.7|Odessa
UG|Kampala|0.35|32.6
US|New York|40.7|-74.0|New York City;NYC
US|Los Angeles|34.05|-118.25
US|Chicago|41.9|-87.65
US|Houston|29.75|-95.35
US|Phoenix|33.45|-112.05
US|Philadelphia|39.95|-75.15
US|San Antonio|29.4|-98.5
US|San Diego|32.7|-117.15
US|Dallas|32.8|-96.8
US|San Jose|37.35|-121.9
US|Austin|30.25|-97.75
US|Jacksonville|30.3|-81.65
US|Columbus|39.95|-83.0
US|Charlotte|35.2|-80.85
US|San Francisco|37.75|-122.4
US|Indianapolis|39.75|-86.15
US|Seattle|47.6|-122.3
US|Denver|39.75|-105.0
US|Washington|38.9|-77.05|Washington DC;Washington D.C.
US|Boston|42.35|-71.05
US|Nashville|36.15|-86.8
US|Detroit|42.35|-83.05
US|Portland|45.5|-122.7
US|Las Vegas|36.15|-115.15
US|Atlanta|33.75|-84.4
US|Miami|25.75|-80.2
US|Minneapolis|44.95|-93.25
US|Salt Lake City|40.75|-111.9
US|Kansas City|39.1|-94.6
US|St. Louis|38.65|-90.2|Saint Louis;St Louis
US|Pittsburgh|40.45|-80.0
US|Cincinnati|39.1|-84.5
US|Cleveland|41.5|-81.7
US|Raleigh|35.8|-78.65
US|Baltimore|39.3|-76.6
US|Tampa|27.95|-82.45
US|Orlando|28.55|-81.4
US|New Orleans|29.95|-90.05
US|Sacramento|38.6|-121.5
US|Oakland|37.8|-122.25
US|Palo Alto|37.45|-122.15
US|Mountain View|37.4|-122.1
US|Ashburn|39.05|-77.5
US|Reston|38.95|-77.35
US|Boardman|45.85|-119.7
US|Hillsboro|45.5|-122.95
US|Council Bluffs|41.25|-95.85
US|The Dalles|45.6|-121.2
US|Albuquerque|35.1|-106.65
US|Honolulu|21.3|-157.85
US|Anchorage|61.2|-149.9
US|Madison|43.05|-89.4
US|Milwaukee|43.05|-87.9
US|Boulder|40.0|-105.25
US|Ann Arbor|42.3|-83.75
US|Brooklyn|40.65|-73.95
UY|Montevideo|-34.9|-56.2
UZ|Tashkent|41.3|69.25
VE|Caracas|10.5|-66.9
VN|Ho Chi Minh City|10.8|106.65|Saigon
VN|Hanoi|21.0|105.85
VN|Da Nang|16.05|108.2
ZA|Johannesburg|-26.2|28.05
ZA|Cape Town|-33.9|18.4
ZA|Durban|-29.85|31.0
ZA|Pretoria|-25.75|28.2
ZM|Lusaka|-15.4|28.3
ZW|Harare|-17.8|31.05
`;

export const COUNTRIES = `
AD|42.5|1.5
AE|24.0|54.0
AF|33.9|67.7
AG|17.1|-61.8
AL|41.2|20.2
AM|40.1|45.0
AO|-11.2|17.9
AR|-38.4|-63.6
AT|47.5|14.6
AU|-25.3|133.8
AZ|40.1|47.6
BA|43.9|17.7
BB|13.2|-59.5
BD|23.7|90.4
BE|50.5|4.5
BF|12.2|-1.6
BG|42.7|25.5
BH|26.0|50.6
BI|-3.4|29.9
BJ|9.3|2.3
BN|4.5|114.7
BO|-16.3|-63.6
BR|-14.2|-51.9
BS|25.0|-77.4
BT|27.5|90.4
BW|-22.3|24.7
BY|53.7|28.0
BZ|17.2|-88.5
CA|56.1|-106.3
CD|-4.0|21.8
CF|6.6|20.9
CG|-0.2|15.8
CH|46.8|8.2
CI|7.5|-5.5
CL|-35.7|-71.5
CM|7.4|12.4
CN|35.9|104.2
CO|4.6|-74.3
CR|9.7|-83.8
CU|21.5|-77.8
CV|16.0|-24.0
CY|35.1|33.4
CZ|49.8|15.5
DE|51.2|10.5
DJ|11.8|42.6
DK|56.3|9.5
DM|15.4|-61.4
DO|18.7|-70.2
DZ|28.0|1.7
EC|-1.8|-78.2
EE|58.6|25.0
EG|26.8|30.8
ER|15.2|39.8
ES|40.5|-3.7
ET|9.1|40.5
FI|61.9|25.7
FJ|-17.7|178.1
FM|7.4|150.6
FR|46.2|2.2
GA|-0.8|11.6
GB|54.0|-2.0
GD|12.1|-61.7
GE|42.3|43.4
GH|7.9|-1.0
GL|71.7|-42.6
GM|13.4|-15.3
GN|9.9|-9.7
GQ|1.7|10.3
GR|39.1|21.8
GT|15.8|-90.2
GW|11.8|-15.2
GY|4.9|-58.9
HK|22.3|114.2
HN|15.2|-86.2
HR|45.1|15.2
HT|19.0|-72.3
HU|47.2|19.5
ID|-0.8|113.9
IE|53.4|-8.2
IL|31.0|34.9
IN|20.6|79.0
IQ|33.2|43.7
IR|32.4|53.7
IS|65.0|-19.0
IT|41.9|12.6
JM|18.1|-77.3
JO|30.6|36.2
JP|36.2|138.3
KE|0.0|37.9
KG|41.2|74.8
KH|12.6|105.0
KI|1.9|-157.4
KM|-11.9|43.9
KN|17.4|-62.8
KP|40.3|127.5
KR|35.9|127.8
KW|29.3|47.5
KZ|48.0|66.9
LA|19.9|102.5
LB|33.9|35.9
LC|13.9|-61.0
LI|47.2|9.6
LK|7.9|80.8
LR|6.4|-9.4
LS|-29.6|28.2
LT|55.2|23.9
LU|49.8|6.1
LV|56.9|24.6
LY|26.3|17.2
MA|31.8|-7.1
MC|43.7|7.4
MD|47.4|28.4
ME|42.7|19.4
MG|-18.8|46.9
MH|7.1|171.2
MK|41.6|21.7
ML|17.6|-4.0
MM|21.9|95.9
MN|46.9|103.8
MO|22.2|113.5
MR|21.0|-10.9
MT|35.9|14.4
MU|-20.3|57.6
MV|3.2|73.2
MW|-13.3|34.3
MX|23.6|-102.6
MY|4.2|101.9
MZ|-18.7|35.5
NA|-22.9|18.5
NE|17.6|8.1
NG|9.1|8.7
NI|12.9|-85.2
NL|52.1|5.3
NO|60.5|8.5
NP|28.4|84.1
NR|-0.5|166.9
NZ|-40.9|174.9
OM|21.5|55.9
PA|8.5|-80.8
PE|-9.2|-75.0
PG|-6.3|143.9
PH|12.9|121.8
PK|30.4|69.3
PL|51.9|19.1
PR|18.2|-66.6
PS|31.9|35.2
PT|39.4|-8.2
PW|7.5|134.6
PY|-23.4|-58.4
QA|25.4|51.2
RO|45.9|25.0
RS|44.0|21.0
RU|61.5|105.3
RW|-1.9|29.9
SA|23.9|45.1
SB|-9.6|160.2
SC|-4.7|55.5
SD|12.9|30.2
SE|60.1|18.6
SG|1.35|103.8
SI|46.2|15.0
SK|48.7|19.7
SL|8.5|-11.8
SM|43.9|12.5
SN|14.5|-14.5
SO|5.2|46.2
SR|3.9|-56.0
SS|6.9|31.3
ST|0.2|6.6
SV|13.8|-88.9
SY|34.8|39.0
SZ|-26.5|31.5
TD|15.5|18.7
TG|8.6|0.8
TH|15.9|101.0
TJ|38.9|71.3
TL|-8.9|125.7
TM|38.97|59.6
TN|33.9|9.5
TO|-21.2|-175.2
TR|39.0|35.2
TT|10.7|-61.2
TV|-7.1|177.6
TW|23.7|121.0
TZ|-6.4|34.9
UA|48.4|31.2
UG|1.4|32.3
US|39.8|-98.6
UY|-32.5|-55.8
UZ|41.4|64.6
VA|41.9|12.45
VC|12.98|-61.3
VE|6.4|-66.6
VN|14.1|108.3
VU|-15.4|166.96
WS|-13.8|-172.1
XK|42.6|20.9
YE|15.6|48.5
ZA|-30.6|22.9
ZM|-13.1|27.8
ZW|-19.0|29.2
`;

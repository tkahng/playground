-- migrate:up
-- Finds the nearest place in metres. The index on geom measures in degrees.
CREATE INDEX populated_places_geography_idx
ON gis.populated_places USING GIST ((geom::gis.geography));

-- The places in Natural Earth 5.1.2 that have no province name or no country code, such as Singapore.
-- adm1name is empty for them. Kosovo, Northern Cyprus and Somaliland have no code there, so they get
-- XK, CY and SO, the codes that the IP address database uses.
-- An empty table stays empty: the loader fills it with all places, and hellos use the IP address until then.
INSERT INTO gis.populated_places (
    scalerank, labelrank, featurecla, name, nameascii, sov0name, adm0name, adm0_a3, iso_a2,
    pop_max, min_zoom, adm1name, geom
)
SELECT
    scalerank, labelrank, featurecla, name, nameascii, sov0name, adm0name, adm0_a3, iso_a2,
    pop_max, min_zoom, adm1name, point
FROM (
    SELECT *, gis.ST_SetSRID(gis.ST_MakePoint(lon, lat), 4326) AS point
    FROM (VALUES
        (7, 0, 'Admin-0 region capital', 'Oranjestad', 'Oranjestad', 'Kingdom of the Netherlands', 'Aruba', 'ABW', 'AW', 68775, 6.7, '', -70.02552621251468::float8, 12.521502808252649::float8),
        (6, 0, 'Admin-0 capital', 'Andorra', 'Andorra', 'Andorra', 'Andorra', 'AND', 'AD', 53998, 6.0, '', 1.5265942551654812::float8, 42.5107534941671::float8),
        (4, 0, 'Admin-0 region capital', 'Pago Pago', 'Pago Pago', 'United States', 'American Samoa', 'ASM', 'AS', 12576, 5.6, '', -170.7066451::float8, -14.2766105::float8),
        (7, 0, 'Scientific station', 'Aboa Station', 'Aboa Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 18, 6.1, '', -13.4167111::float8, -75.0495935::float8),
        (7, 0, 'Scientific station', 'Amundsen–Scott South Pole Station', 'AmundseniScott South Pole Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 200, 5.0, '', 176.9944521::float8, -89.9999998::float8),
        (8, 0, 'Scientific station', 'Artigas Base', 'Artigas Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 60, 7.0, '', -58.8638641::float8, -62.1738867::float8),
        (7, 0, 'Scientific station', 'Base Presidente Montalva', 'Base Presidente Montalva', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 150, 5.0, '', -58.9076523::float8, -62.1827436::float8),
        (7, 0, 'Scientific station', 'Belgrano II Base', 'Belgrano II Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 100, 6.1, '', -34.6166832::float8, -77.8663208::float8),
        (7, 0, 'Scientific station', 'Capitan Arturo Prat Station', 'Capitan Arturo Prat Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 41, 6.1, '', -59.6833185::float8, -62.4995068::float8),
        (7, 0, 'Scientific station', 'Carlini Base', 'Carlini Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 60, 6.1, '', -58.650476::float8, -62.2241439::float8),
        (7, 0, 'Scientific station', 'Casey Station', 'Casey Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 200, 3.0, '', 110.536214::float8, -66.2860861::float8),
        (7, 0, 'Scientific station', 'Concordia Research Station', 'Concordia Research Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 30, 6.7, '', 124.1670357::float8, -74.6663094::float8),
        (7, 0, 'Scientific station', 'Davis Station', 'Davis Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 70, 6.1, '', 78.1407351::float8, -68.7776744::float8),
        (7, 0, 'Scientific station', 'Dumont d''Urville Station', 'Dumont d''Urville Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 120, 4.0, '', 139.9636836::float8, -66.7750509::float8),
        (7, 0, 'Scientific station', 'Elephant Island', 'Elephant Island', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 6, 6.1, '', -57.9999846::float8, -61.999589::float8),
        (7, 0, 'Scientific station', 'Escudero Base', 'Escudero Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 20, 6.1, '', -58.9526658::float8, -62.1949625::float8),
        (7, 0, 'Scientific station', 'Esperanza Base', 'Esperanza Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 250, 3.0, '', -57.0259015::float8, -63.3753287::float8),
        (7, 0, 'Scientific station', 'Gen. O''Higgins Base', 'Gen. O''Higgins Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 44, 6.1, '', -57.8895935::float8, -63.3284182::float8),
        (7, 0, 'Scientific station', 'Great Wall Station', 'Great Wall Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 40, 5.0, '', -58.9666956::float8, -62.21632::float8),
        (7, 0, 'Scientific station', 'Halley Station', 'Halley Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 70, 6.1, '', -26.4741567::float8, -76.0922632::float8),
        (7, 0, 'Scientific station', 'King Sejong Station', 'King Sejong Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 90, 6.1, '', -58.7715988::float8, -62.2248534::float8),
        (7, 0, 'Scientific station', 'Maitri Station', 'Maitri Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 65, 6.1, '', 11.7304584::float8, -70.7821796::float8),
        (7, 0, 'Scientific station', 'Marambio Base', 'Marambio Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 150, 5.0, '', -56.6500153::float8, -64.2328894::float8),
        (7, 0, 'Scientific station', 'Mawson Station', 'Mawson Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 60, 6.1, '', 62.8750007::float8, -67.6145203::float8),
        (7, 0, 'Scientific station', 'McMurdo Station', 'McMurdo Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 1000, 3.0, '', 166.8694157::float8, -77.7322824::float8),
        (7, 0, 'Scientific station', 'Mirny Station', 'Mirny Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 169, 3.0, '', 93.0062885::float8, -66.5755295::float8),
        (7, 0, 'Scientific station', 'Neumayer Station III', 'Neumayer Station III', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 40, 6.1, '', -7.838438::float8, -70.8903967::float8),
        (7, 0, 'Scientific station', 'Novolazarevskaya Station', 'Novolazarevskaya Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 70, 6.1, '', -11.8502129::float8, -71.3012347::float8),
        (7, 0, 'Scientific station', 'Orcadas Station', 'Orcadas Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 45, 6.1, '', -44.7333008::float8, -60.7328963::float8),
        (7, 0, 'Scientific station', 'Palmer Station', 'Palmer Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 46, 4.0, '', -64.0468756::float8, -64.7624134::float8),
        (7, 0, 'Scientific station', 'Peter I Island', 'Peter I Island', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 1, 6.1, '', -90.584203::float8, -68.7951614::float8),
        (7, 0, 'Scientific station', 'Rothera Station', 'Rothera Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 130, 4.0, '', -68.1235405::float8, -67.5647756::float8),
        (7, 0, 'Scientific station', 'San Martín Base', 'San Martin Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 20, 6.1, '', -67.0999976::float8, -68.1163216::float8),
        (7, 0, 'Scientific station', 'Scott Base', 'Scott Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 85, 6.7, '', 166.7491023::float8, -77.8469382::float8),
        (7, 0, 'Scientific station', 'Showa Station', 'Showa Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 60, 6.1, '', 39.7460831::float8, -69.0303925::float8),
        (7, 0, 'Scientific station', 'Signy Research Station', 'Signy Research Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 8, 6.1, '', -45.6007033::float8, -60.6313081::float8),
        (7, 0, 'Scientific station', 'Sobral Base', 'Sobral Base', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 40, 6.1, '', -40.5015315::float8, -81.1790847::float8),
        (7, 0, 'Scientific station', 'Svea Station', 'Svea Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 10, 6.1, '', -11.2166903::float8, -74.5829036::float8),
        (7, 0, 'Scientific station', 'Troll Station', 'Troll Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 44, 6.1, '', 2.5333231::float8, -72.0162903::float8),
        (7, 0, 'Scientific station', 'Vostok Station', 'Vostok', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 25, 6.7, '', 106.8000337::float8, -78.4662842::float8),
        (7, 0, 'Scientific station', 'Wasa Station', 'Wasa Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 10, 6.1, '', -13.4167111::float8, -73.0496122::float8),
        (7, 0, 'Scientific station', 'Zhongshan Station', 'Zhongshan Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 60, 6.1, '', 76.3392981::float8, -69.434063::float8),
        (7, 0, 'Scientific station', 'Zucchelli Station', 'Zucchelli Station', 'Indeterminate', 'Antarctica', 'ATA', 'AQ', 80, 6.7, '', 164.2190271::float8, -74.6191926::float8),
        (4, 0, 'Admin-0 capital', 'Saint John''s', 'Saint John''s', 'Antigua and Barbuda', 'Antigua and Barbuda', 'ATG', 'AG', 35499, 5.1, '', -61.8500338::float8, 17.1180365::float8),
        (4, 0, 'Admin-0 capital', 'Manama', 'Manama', 'Bahrain', 'Bahrain', 'BHR', 'BH', 563920, 5.6, '', 50.5830517::float8, 26.2361363::float8),
        (4, 0, 'Populated place', 'Freeport', 'Freeport', 'Bahamas, The', 'The Bahamas', 'BHS', 'BS', 25383, 5.6, '', -78.7000131::float8, 26.5332758::float8),
        (3, 0, 'Admin-0 capital', 'Nassau', 'Nassau', 'Bahamas, The', 'The Bahamas', 'BHS', 'BS', 227940, 5.0, '', -77.3500438::float8, 25.0833901::float8),
        (3, 0, 'Admin-0 region capital', 'Hamilton', 'Hamilton', 'United Kingdom', 'Bermuda', 'BMU', 'BM', 52320, 5.0, '', -64.7839374::float8, 32.2941903::float8),
        (6, 0, 'Admin-1 capital', 'Avarua', 'Avarua', 'New Zealand', 'Cook Islands', 'COK', 'CK', 5445, 6.0, '', -159.7854367::float8, -21.1962256::float8),
        (9, 0, 'Admin-1 capital', 'San Andrés', 'San Andres', 'Colombia', 'Colombia', 'COL', 'CO', 58257, 7.0, '', -81.6903266::float8, 12.5621371::float8),
        (6, 0, 'Admin-0 capital', 'Moroni', 'Moroni', 'Comoros', 'Comoros', 'COM', 'KM', 128698, 6.0, '', 43.2402441::float8, -11.7041577::float8),
        (7, 0, 'Populated place', 'Mindelo', 'Mindelo', 'Cape Verde', 'Cape Verde', 'CPV', 'CV', 70611, 6.7, '', -25.0000092::float8, 16.8837614::float8),
        (3, 0, 'Admin-0 capital', 'Praia', 'Praia', 'Cape Verde', 'Cape Verde', 'CPV', 'CV', 113364, 5.0, '', -23.5166889::float8, 14.916698::float8),
        (7, 0, 'Admin-0 region capital', 'Willemstad', 'Willemstad', 'Kingdom of the Netherlands', 'Curacao', 'CUW', 'CW', 146813, 6.7, '', -68.87235603135242::float8, 12.112289523294688::float8),
        (7, 0, 'Admin-0 region capital', 'George Town', 'George Town', 'United Kingdom', 'Cayman Islands', 'CYM', 'KY', 4268, 6.7, '', -81.37156994982368::float8, 19.294748156110312::float8),
        (8, 0, 'Admin-1 capital', 'Famagusta', 'Famagusta', 'Northern Cyprus', 'Northern Cyprus', 'CYN', 'CY', 42526, 7.0, '', 33.9500101::float8, 35.1250252::float8),
        (10, 0, 'Admin-1 capital', 'Kyrenia', 'Kyrenia', 'Northern Cyprus', 'Northern Cyprus', 'CYN', 'CY', 26701, 9.0, '', 33.3330036::float8, 35.3259991::float8),
        (3, 0, 'Admin-0 capital', 'Nicosia', 'Nicosia', 'Cyprus', 'Cyprus', 'CYP', 'CY', 224300, 5.0, '', 33.3666349::float8, 35.1666765::float8),
        (7, 0, 'Populated place', 'Arrecife', 'Arrecife', 'Kingdom of Spain', 'Spain', 'ESP', 'ES', 52944, 6.1, '', -13.5378328::float8, 28.9690492::float8),
        (4, 0, 'Admin-1 capital', 'Las Palmas', 'Las Palmas', 'Kingdom of Spain', 'Spain', 'ESP', 'ES', 378495, 5.1, '', -15.429999::float8, 28.099976::float8),
        (6, 0, 'Admin-1 capital', 'Santa Cruz de Tenerife', 'Santa Cruz de Tenerife', 'Kingdom of Spain', 'Spain', 'ESP', 'ES', 336061, 6.0, '', -16.2500007::float8, 28.4699793::float8),
        (7, 0, 'Populated place', 'Fox Bay', 'Fox Bay', 'United Kingdom', 'Falkland Islands', 'FLK', 'FK', 120, 6.1, '', -60.0869631::float8, -51.95059::float8),
        (3, 0, 'Admin-0 region capital', 'Stanley', 'Stanley', 'United Kingdom', 'Falkland Islands', 'FLK', 'FK', 2213, 5.0, '', -57.8499679::float8, -51.700011::float8),
        (6, 0, 'Admin-0 capital', 'Palikir', 'Palikir', 'Federated States of Micronesia', 'Federated States of Micronesia', 'FSM', 'FM', 4645, 6.0, '', 158.1499743::float8, 6.9166437::float8),
        (4, 0, 'Admin-0 capital', 'Saint George''s', 'Saint George''s', 'Grenada', 'Grenada', 'GRD', 'GD', 33734, 5.1, '', -61.7416432::float8, 12.0526334::float8),
        (6, 0, 'Populated place', 'Kangersuatsiaq', 'Kangersuatsiaq', 'Denmark', 'Greenland', 'GRL', 'GL', 200, 6.0, '', -55.5491189::float8, 72.3796396::float8),
        (7, 0, 'Populated place', 'Kullorsuaq', 'Kullorsuaq', 'Denmark', 'Greenland', 'GRL', 'GL', 450, 6.7, '', -57.224986::float8, 74.5780629::float8),
        (6, 0, 'Populated place', 'Savissivik', 'Savissivik', 'Denmark', 'Greenland', 'GRL', 'GL', 66, 6.0, '', -65.1124806::float8, 76.0194762::float8),
        (6, 0, 'Admin-1 capital', 'Tasiilaq', 'Tasiilaq', 'Denmark', 'Greenland', 'GRL', 'GL', 1829, 6.0, '', -37.6337371::float8, 65.6018693::float8),
        (7, 0, 'Populated place', 'Tasiusaq', 'Tasiusaq', 'Denmark', 'Greenland', 'GRL', 'GL', 250, 6.7, '', -56.0598137::float8, 73.3690023::float8),
        (6, 0, 'Populated place', 'Uummannaq', 'Uummannaq', 'Denmark', 'Greenland', 'GRL', 'GL', 1299, 6.0, '', -52.1229344::float8, 70.6750234::float8),
        (6, 0, 'Admin-0 region capital', 'Agana', 'Agana', 'United States', 'Guam', 'GUM', 'GU', 122411, 6.0, '', 144.750017::float8, 13.4700163::float8),
        (0, 0, 'Admin-0 region capital', 'Hong Kong', 'Hong Kong', 'China', 'Hong Kong S.A.R.', 'HKG', 'HK', 7206000, 3.0, '', 114.1830635::float8, 22.3069268::float8),
        (7, 0, 'Admin-0 region capital', 'Douglas', 'Douglas', 'United Kingdom', 'Isle of Man', 'IMN', 'IM', 35854, 6.7, '', -4.480269097598402::float8, 54.14912168202999::float8),
        (6, 0, 'Admin-0 capital', 'Tarawa', 'Tarawa', 'Kiribati', 'Kiribati', 'KIR', 'KI', 28802, 6.0, '', 173.0175708::float8, 1.3381875::float8),
        (4, 0, 'Admin-0 capital', 'Basseterre', 'Basseterre', 'Saint Kitts and Nevis', 'Saint Kitts and Nevis', 'KNA', 'KN', 21887, 5.6, '', -62.7170093::float8, 17.3020305::float8),
        (7, 8, 'Populated place', 'Pec', 'Pec', 'Kosovo', 'Kosovo', 'KOS', 'XK', 105163, 6.1, 'Ðakovica', 20.3107393::float8, 42.6603276::float8),
        (4, 8, 'Admin-0 capital', 'Pristina', 'Pristina', 'Kosovo', 'Kosovo', 'KOS', 'XK', 465186, 5.6, 'Pristina', 21.1659843::float8, 42.6667096::float8),
        (8, 8, 'Populated place', 'Prizren', 'Prizren', 'Kosovo', 'Kosovo', 'KOS', 'XK', 171464, 7.0, 'Prizren', 20.7500923::float8, 42.2293203::float8),
        (4, 0, 'Admin-0 capital', 'Castries', 'Castries', 'Saint Lucia', 'Saint Lucia', 'LCA', 'LC', 37963, 5.6, '', -60.99287543435381::float8, 14.007874585883364::float8),
        (7, 0, 'Admin-0 capital', 'Vaduz', 'Vaduz', 'Liechtenstein', 'Liechtenstein', 'LIE', 'LI', 36281, 6.7, '', 9.5166695::float8, 47.1337238::float8),
        (6, 0, 'Admin-0 region capital', 'Macau', 'Macau', 'China', 'Macau S.A.R', 'MAC', 'MO', 568700, 6.0, '', 113.54437522184952::float8, 22.18913523490745::float8),
        (6, 0, 'Admin-0 capital', 'Monaco', 'Monaco', 'Monaco', 'Monaco', 'MCO', 'MC', 36371, 5.1, '', 7.4069132::float8, 43.7396457::float8),
        (3, 0, 'Admin-0 capital', 'Malé', 'Male', 'Maldives', 'Maldives', 'MDV', 'MV', 112927, 5.0, '', 73.5089005260037::float8, 4.17203699470936::float8),
        (6, 0, 'Admin-0 capital', 'Majuro', 'Majuro', 'Marshall Islands', 'Marshall Islands', 'MHL', 'MH', 25400, 6.0, '', 171.3800002::float8, 7.1030043::float8),
        (3, 0, 'Admin-0 capital', 'Valletta', 'Valletta', 'Malta', 'Malta', 'MLT', 'MT', 368250, 5.0, '', 14.5147107::float8, 35.8997325::float8),
        (7, 0, 'Admin-1 capital', 'Capitol Hill', 'Capitol Hill', 'United States', 'Northern Mariana Islands', 'MNP', 'MP', 2500, 6.1, '', 145.7505761::float8, 15.2112537::float8),
        (7, 0, 'Populated place', 'Curepipe', 'Curepipe', 'Mauritius', 'Mauritius', 'MUS', 'MU', 299975, 6.7, '', 57.5166337::float8, -20.3161902::float8),
        (4, 0, 'Admin-0 capital', 'Port Louis', 'Port Louis', 'Mauritius', 'Mauritius', 'MUS', 'MU', 595491, 5.6, '', 57.4999939::float8, -20.1666386::float8),
        (7, 0, 'Admin-1 capital', 'Koror', 'Koror', 'Palau', 'Palau', 'PLW', 'PW', 11200, 6.7, '', 134.4695009::float8, 7.3452264::float8),
        (6, 0, 'Admin-0 capital', 'Melekeok', 'Melekeok', 'Palau', 'Palau', 'PLW', 'PW', 7026, 6.0, '', 134.6265485::float8, 7.4873962::float8),
        (10, 0, 'Admin-1 capital', 'Daru', 'Daru', 'Papua New Guinea', 'Papua New Guinea', 'PNG', 'PG', 15214, 7.0, '', 143.2337226::float8, -9.109152::float8),
        (6, 0, 'Populated place', 'Arecibo', 'Arecibo', 'United States', 'Puerto Rico', 'PRI', 'PR', 69307, 6.0, '', -66.7299943::float8, 18.440023::float8),
        (7, 0, 'Populated place', 'Mayagüez', 'Mayaguez', 'United States', 'Puerto Rico', 'PRI', 'PR', 291339, 6.7, '', -67.1397109::float8, 18.2015104::float8),
        (7, 0, 'Populated place', 'Ponce', 'Ponce', 'United States', 'Puerto Rico', 'PRI', 'PR', 160334, 6.7, '', -66.6166421::float8, 18.0003858::float8),
        (3, 0, 'Admin-1 capital', 'San Juan', 'San Juan', 'United States', 'Puerto Rico', 'PRI', 'PR', 2478905, 5.0, '', -66.1299793::float8, 18.440023::float8),
        (8, 0, 'Populated place', 'Al Khalil', 'Al Khalil', 'Israel', 'Palestine', 'PSX', 'PS', 280321, 7.0, '', 35.0955733::float8, 31.5405929::float8),
        (4, 0, 'Admin-0 region capital', 'Gaza City', 'Gaza', 'Israel', 'Palestine', 'PSX', 'PS', 505700, 5.6, '', 34.4450187::float8, 31.5299992::float8),
        (7, 0, 'Populated place', 'Nablus', 'Nablus', 'Israel', 'Palestine', 'PSX', 'PS', 215981, 6.7, '', 35.2544266::float8, 32.2214815::float8),
        (10, 0, 'Admin-0 region capital', 'Ramallah', 'Ramallah', 'Israel', 'Palestine', 'PSX', 'PS', 24599, 9.0, '', 35.2062094::float8, 31.9029448::float8),
        (4, 0, 'Admin-0 region capital', 'Papeete', 'Papeete', 'French Republic', 'French Polynesia', 'PYF', 'PF', 131695, 5.6, '', -149.5666694::float8, -17.5333626::float8),
        (6, 0, 'Admin-0 capital alt', 'Bir Lehlou', 'Bir Lehlou', 'Western Sahara', 'Western Sahara', 'SAH', 'EH', 500, 6.0, '', -9.6525222::float8, 26.1191667::float8),
        (0, 0, 'Admin-0 capital', 'Singapore', 'Singapore', 'Singapore', 'Singapore', 'SGP', 'SG', 5183700, 2.1, '', 103.8538748::float8, 1.2949793::float8),
        (7, 0, 'Admin-1 capital', 'Grytviken', 'Grytviken', 'United Kingdom', 'South Georgia and the Islands', 'SGS', 'GS', 99, 6.1, '', -36.5079889::float8, -54.280577::float8),
        (7, 0, 'Admin-0 capital', 'San Marino', 'San Marino', 'San Marino', 'San Marino', 'SMR', 'SM', 29579, 6.1, '', 12.4417702::float8, 43.9360958::float8),
        (4, 0, 'Populated place', 'Berbera', 'Berbera', 'Somaliland', 'Somaliland', 'SOL', 'SO', 242344, 5.6, '', 45.0164148::float8, 10.4355504::float8),
        (7, 0, 'Populated place', 'Boorama', 'Boorama', 'Somaliland', 'Somaliland', 'SOL', 'SO', 67664, 6.7, '', 43.1800411::float8, 9.9404126::float8),
        (7, 0, 'Admin-1 capital', 'Burco', 'Burco', 'Somaliland', 'Somaliland', 'SOL', 'SO', 106593, 6.1, '', 45.5400004::float8, 9.5203866::float8),
        (10, 0, 'Admin-1 capital', 'Ceerigaabo', 'Ceerigaabo', 'Somaliland', 'Somaliland', 'SOL', 'SO', 180000, 9.0, '', 47.3333046::float8, 10.5832981::float8),
        (3, 0, 'Admin-0 capital', 'Hargeisa', 'Hargeysa', 'Somaliland', 'Somaliland', 'SOL', 'SO', 477876, 5.0, '', 44.06531::float8, 9.5600224::float8),
        (10, 0, 'Admin-1 capital', 'Laascaanood', 'Laascaanood', 'Somaliland', 'Somaliland', 'SOL', 'SO', 60100, 7.0, '', 47.3166996::float8, 8.4332971::float8),
        (7, 0, 'Populated place', 'Maydh', 'Maydh', 'Somaliland', 'Somaliland', 'SOL', 'SO', 30000, 6.7, '', 47.097528::float8, 10.9800908::float8),
        (10, 0, 'Admin-1 capital', 'Santo António', 'Santo Antonio', 'Sao Tome and Principe', 'Sao Tome and Principe', 'STP', 'ST', 1156, 7.0, '', 7.4120045::float8, 1.6450021::float8),
        (3, 0, 'Admin-0 capital', 'São Tomé', 'Sao Tome', 'Sao Tome and Principe', 'Sao Tome and Principe', 'STP', 'ST', 88219, 5.0, '', 6.729649806269851::float8, 0.3374664069826239::float8),
        (3, 0, 'Admin-0 capital', 'Victoria', 'Victoria', 'Seychelles', 'Seychelles', 'SYC', 'SC', 33576, 5.0, '', 55.4499898::float8, -4.6166317::float8),
        (7, 0, 'Admin-0 region capital', 'Grand Turk', 'Grand Turk', 'United Kingdom', 'Turks and Caicos Islands', 'TCA', 'TC', 5801, 6.7, '', -71.1359786::float8, 21.4664274::float8),
        (7, 0, 'Populated place', 'Neiafu', 'Neiafu', 'Tonga', 'Tonga', 'TON', 'TO', 7391, 6.7, '', -173.9832927::float8, -18.6495735::float8),
        (3, 0, 'Admin-0 capital', 'Nuku''alofa', 'Nukualofa', 'Tonga', 'Tonga', 'TON', 'TO', 42620, 5.0, '', -175.2205645::float8, -21.1385124::float8),
        (6, 0, 'Admin-0 capital', 'Funafuti', 'Funafuti', 'Tuvalu', 'Tuvalu', 'TUV', 'TV', 4749, 6.0, '', 179.2166471::float8, -8.516652::float8),
        (4, 0, 'Admin-0 capital', 'Kingstown', 'Kingstown', 'Saint Vincent and the Grenadines', 'Saint Vincent and the Grenadines', 'VCT', 'VC', 49485, 5.1, '', -61.220236420747256::float8, 13.155756013621149::float8),
        (7, 0, 'Populated place', 'Christiansted', 'Christiansted', 'United States', 'United States Virgin Islands', 'VIR', 'VI', 32543, 6.7, '', -64.749986::float8, 17.7503752::float8),
        (3, 0, 'Admin-0 capital', 'Apia', 'Apia', 'Samoa', 'Samoa', 'WSM', 'WS', 61916, 5.0, '', -171.76859897688345::float8, -13.835714958212938::float8)
    ) AS value (
        scalerank, labelrank, featurecla, name, nameascii, sov0name, adm0name, adm0_a3, iso_a2,
        pop_max, min_zoom, adm1name, lon, lat
    )
) AS missing
WHERE EXISTS (SELECT 1 FROM gis.populated_places)
AND NOT EXISTS (
    SELECT 1
    FROM gis.populated_places place
    WHERE place.adm0_a3 = missing.adm0_a3
    AND place.name = missing.name
    AND gis.ST_Equals(place.geom, missing.point)
);

-- migrate:down
DELETE FROM gis.populated_places WHERE adm1name = '' OR adm0_a3 IN ('KOS', 'CYN', 'SOL');
DROP INDEX IF EXISTS gis.populated_places_geography_idx;

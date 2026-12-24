export const language = localStorage.getItem('tossr-language') === 'pl' ? 'pl' : 'en';
document.documentElement.lang = language;
const pl:Record<string,string> = {
  Files:'Pliki', Drops:'Skrzynki', 'Shared links':'Udostępnione linki','Shared with me':'Udostępnione mi',
  Settings:'Ustawienia',Activity:'Aktywność',Administration:'Administracja','Log out':'Wyloguj',
  'New folder':'Nowy folder','Search files':'Szukaj plików',Upload:'Prześlij',Download:'Pobierz',
  'Upload a folder':'Prześlij folder',Rename:'Zmień nazwę',Delete:'Usuń',Move:'Przenieś',Open:'Otwórz',
  'Share link':'Udostępnij link',Name:'Nazwa',Size:'Rozmiar',Added:'Dodano',Storage:'Pamięć',
  Notifications:'Powiadomienia',Commands:'Polecenia','Mark all read':'Oznacz jako przeczytane',
  'No notifications':'Brak powiadomień','Drop to upload':'Upuść, aby przesłać', 'Download as zip':'Pobierz jako ZIP',
  'Inherited access…':'Dziedziczenie dostępu…', 'Select all':'Zaznacz wszystko', 'Show in folder':'Pokaż w folderze'
};
export const tr=(key:string)=>language==='pl'?pl[key]||key:key;

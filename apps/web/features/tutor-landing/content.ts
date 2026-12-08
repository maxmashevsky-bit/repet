type Testimonial = {
  quote: string;
  author: string;
  goal: string;
};

export const lessonOffer = {
  durationMinutes: 45,
  regularPrice: "1\u202f200 ₽",
  previousPrice: "1\u202f500 ₽",
};

export const tutorProfile: {
  name: string;
  bookingHref: string;
  telegramHref: string;
  reviews: readonly Testimonial[];
} = {
  name: "Максим",
  bookingHref: "https://vk.me/max4625",
  telegramHref: "https://t.me/hibstermax1",
  // Добавляйте опубликованные с согласия автора отзывы: { quote, author, goal }.
  reviews: []
};

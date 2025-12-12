import axios from 'axios'

const client = axios.create({
  baseURL: '/api',
  withCredentials: true,
})

client.interceptors.response.use(
  (res) => res,
  (err) => {
    // basic error logging; will expand later
    console.error('API error', err)
    return Promise.reject(err)
  }
)

export default client

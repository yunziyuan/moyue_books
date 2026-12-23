import axios from 'axios'
import { getToken } from './auth'
import { API_BASE } from '@/config'

// 公开书源接口
const BASE = `${API_BASE}/book-sources`

export const bookSourceApi = {
  list() {
    return axios.get(BASE)
  },

  updateEnabled(enabled) {
    return axios.put(`${BASE}/enabled`, { enabled })
  },

  create(data) {
    return axios.post(BASE, data)
  },

  update(id, data) {
    return axios.put(`${BASE}/${id}`, data)
  },

  remove(id) {
    return axios.delete(`${BASE}/${id}`)
  },

  test(data) {
    return axios.post(`${BASE}/test`, data)
  },

  search(params) {
    return axios.get(`${BASE}/search`, { params })
  },

  browse(params) {
    return axios.get(`${BASE}/browse`, { params })
  },

  formats(params) {
    return axios.get(`${BASE}/formats`, { params })
  },

  importBook(data) {
    return axios.post(`${BASE}/import`, data)
  },

  // <img> 无法携带 Authorization 头，封面经后端同源代理并附带 token
  coverUrl(url) {
    if (!url) return ''
    const token = getToken() || ''
    return `${BASE}/cover?url=${encodeURIComponent(url)}&token=${encodeURIComponent(token)}`
  }
}

export default bookSourceApi
